package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/resilience"
	"llm_gateway_service/internal/routing"
	"llm_gateway_service/internal/usage"
)

type ServiceConfig struct {
	RequestTimeout                 time.Duration
	MaxConcurrentGenerations       int
	Retry                          resilience.RetryConfig
	CircuitBreakerFailureThreshold int
	CircuitBreakerRecoveryTimeout  time.Duration
}

type Service struct {
	models    *model.Registry
	providers *provider.Registry
	router    *routing.Router
	tracker   *generation.Tracker
	usage     usage.Recorder
	cfg       ServiceConfig
	semaphore chan struct{}

	cbMu     sync.Mutex
	breakers map[string]*resilience.CircuitBreaker
}

func NewService(
	models *model.Registry,
	providers *provider.Registry,
	router *routing.Router,
	tracker *generation.Tracker,
	usageRecorder usage.Recorder,
	cfg ServiceConfig,
) *Service {
	if cfg.MaxConcurrentGenerations <= 0 {
		cfg.MaxConcurrentGenerations = 64
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 60 * time.Second
	}
	if usageRecorder == nil {
		usageRecorder = usage.NewLogRecorder(nil)
	}
	if tracker == nil {
		tracker = generation.NewTracker()
	}

	return &Service{
		models:    models,
		providers: providers,
		router:    router,
		tracker:   tracker,
		usage:     usageRecorder,
		cfg:       cfg,
		semaphore: make(chan struct{}, cfg.MaxConcurrentGenerations),
		breakers:  make(map[string]*resilience.CircuitBreaker),
	}
}

func (s *Service) ListModels(filter model.ListFilter) ModelsListResponse {
	return ModelsListResponse{
		Models:       s.models.List(filter),
		DefaultModel: s.models.DefaultModelID(),
	}
}

func (s *Service) GetModel(modelID string) (model.Model, error) {
	m, ok := s.models.Get(modelID)
	if !ok {
		return model.Model{}, provider.NewError(provider.CodeModelNotFound, fmt.Sprintf("model %q not found", modelID))
	}
	return m, nil
}

func (s *Service) CancelGeneration(generationID string) bool {
	return s.tracker.Cancel(generationID)
}

func (s *Service) Ready() HealthResponse {
	snapshot := s.providers.HealthSnapshot()
	status := "ready"
	if !s.providers.HasAvailable() {
		status = "unavailable"
	}
	return HealthResponse{
		Status:    status,
		Providers: snapshot,
	}
}

func (s *Service) Generate(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error) {
	if err := s.validateRequest(req); err != nil {
		return nil, err
	}

	release, err := s.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	genCtx, cancelTracker := s.tracker.Register(ctx, req.GenerationID)
	defer cancelTracker()

	genCtx, cancelTimeout := resilience.WithTimeout(genCtx, s.cfg.RequestTimeout)
	defer cancelTimeout()

	caps := requiredCapabilities(req, false)
	targets, err := s.router.Resolve(req.Model, caps)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	var lastErr error

	for _, target := range targets {
		cb := s.breakerFor(target.Provider.Name())
		if !cb.Allow() {
			s.providers.SetStatus(target.Provider.Name(), provider.HealthUnavailable)
			lastErr = provider.NewProviderError(
				provider.CodeProviderUnavailable,
				target.Provider.Name(),
				"provider circuit breaker is open",
				503,
				false,
				nil,
			)
			continue
		}

		attemptReq := *req
		attemptReq.Model = target.Model.ModelID
		attemptReq.ProviderModelID = target.Model.ProviderModelID
		attemptReq.Provider = target.Provider.Name()

		var resp *generation.GenerateResponse
		err := resilience.Do(genCtx, s.cfg.Retry, s.shouldRetry, func(_ int) error {
			var callErr error
			resp, callErr = target.Provider.Generate(genCtx, &attemptReq)
			return callErr
		})
		if err == nil {
			cb.RecordSuccess()
			s.providers.SetStatus(target.Provider.Name(), provider.HealthAvailable)
			duration := time.Since(start)
			resp.SetTiming(duration)
			s.recordUsage(resp.GenerationID, resp.Model, resp.Provider, resp.FinishReason, resp.Usage, resp.ProviderRequestID, 0, duration, "")
			return resp, nil
		}

		if errors.Is(genCtx.Err(), context.Canceled) {
			cancelErr := provider.NewProviderError(provider.CodeGenerationCancelled, target.Provider.Name(), "generation cancelled", 499, false, genCtx.Err())
			s.recordUsage(req.GenerationID, attemptReq.Model, attemptReq.Provider, "", nil, "", 0, time.Since(start), provider.CodeGenerationCancelled)
			return nil, cancelErr
		}

		lastErr = err
		if pe, ok := provider.AsError(err); ok && pe.Retryable {
			cb.RecordFailure()
			s.updateProviderHealth(target.Provider.Name(), cb)
			continue
		}

		// Non-retryable client/validation error: do not fallback blindly.
		s.recordUsage(req.GenerationID, attemptReq.Model, attemptReq.Provider, "", nil, "", 0, time.Since(start), provider.CodeOf(err))
		return nil, err
	}

	if lastErr == nil {
		lastErr = provider.NewError(provider.CodeProviderUnavailable, "no available provider")
	}
	s.recordUsage(req.GenerationID, req.Model, "", "", nil, "", 0, time.Since(start), provider.CodeOf(lastErr))
	return nil, lastErr
}

// Stream opens a normalized event stream. Retries and fallback are performed ONLY
// before any content or tool_call output chunk has been emitted to the consumer.
func (s *Service) Stream(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
	if err := s.validateRequest(req); err != nil {
		return nil, err
	}

	release, err := s.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}

	genCtx, cancelTracker := s.tracker.Register(ctx, req.GenerationID)
	genCtx, cancelTimeout := resilience.WithTimeout(genCtx, s.cfg.RequestTimeout)

	caps := requiredCapabilities(req, true)
	targets, err := s.router.Resolve(req.Model, caps)
	if err != nil {
		cancelTimeout()
		cancelTracker()
		release()
		return nil, err
	}

	start := time.Now()
	var (
		selectedTarget routing.Target
		upstreamCh     <-chan generation.StreamEvent
		lastErr        error
	)

	// Open upstream stream with retry and fallback (no bytes emitted yet).
	for _, target := range targets {
		cb := s.breakerFor(target.Provider.Name())
		if !cb.Allow() {
			s.providers.SetStatus(target.Provider.Name(), provider.HealthUnavailable)
			lastErr = provider.NewProviderError(provider.CodeProviderUnavailable, target.Provider.Name(), "provider circuit breaker is open", 503, false, nil)
			continue
		}

		attemptReq := *req
		attemptReq.Model = target.Model.ModelID
		attemptReq.ProviderModelID = target.Model.ProviderModelID
		attemptReq.Provider = target.Provider.Name()

		var ch <-chan generation.StreamEvent
		openErr := resilience.Do(genCtx, s.cfg.Retry, s.shouldRetry, func(_ int) error {
			var callErr error
			ch, callErr = target.Provider.Stream(genCtx, &attemptReq)
			return callErr
		})
		if openErr == nil {
			selectedTarget = target
			upstreamCh = ch
			break
		}

		if errors.Is(genCtx.Err(), context.Canceled) {
			cancelTimeout()
			cancelTracker()
			release()
			s.recordUsage(req.GenerationID, attemptReq.Model, attemptReq.Provider, "", nil, "", 0, time.Since(start), provider.CodeGenerationCancelled)
			return nil, provider.NewProviderError(provider.CodeGenerationCancelled, target.Provider.Name(), "generation cancelled", 499, false, genCtx.Err())
		}

		lastErr = openErr
		if pe, ok := provider.AsError(openErr); ok && pe.Retryable {
			cb.RecordFailure()
			s.updateProviderHealth(target.Provider.Name(), cb)
			continue
		}

		cancelTimeout()
		cancelTracker()
		release()
		s.recordUsage(req.GenerationID, attemptReq.Model, attemptReq.Provider, "", nil, "", 0, time.Since(start), provider.CodeOf(openErr))
		return nil, openErr
	}

	if upstreamCh == nil {
		cancelTimeout()
		cancelTracker()
		release()
		if lastErr == nil {
			lastErr = provider.NewError(provider.CodeProviderUnavailable, "no available provider")
		}
		s.recordUsage(req.GenerationID, req.Model, "", "", nil, "", 0, time.Since(start), provider.CodeOf(lastErr))
		return nil, lastErr
	}

	out := make(chan generation.StreamEvent, 16)
	cb := s.breakerFor(selectedTarget.Provider.Name())

	go func() {
		defer close(out)
		defer cancelTimeout()
		defer cancelTracker()
		defer release()

		send := func(ev generation.StreamEvent) bool {
			select {
			case <-genCtx.Done():
				return false
			case out <- ev:
				return true
			}
		}

		if !send(generation.StreamEvent{
			Type: generation.EventGenerationStarted,
			Data: generation.StartedEventData{
				GenerationID: req.GenerationID,
				Model:        selectedTarget.Model.ModelID,
				Provider:     selectedTarget.Provider.Name(),
			},
		}) {
			s.recordUsage(req.GenerationID, selectedTarget.Model.ModelID, selectedTarget.Provider.Name(), "", nil, "", 0, time.Since(start), provider.CodeGenerationCancelled)
			return
		}

		var (
			firstTokenMs int64
			hasOutput    bool
			finishReason string
			u            *generation.Usage
			providerReq  string
			errCode      string
		)

		for {
			select {
			case <-genCtx.Done():
				code := provider.CodeGenerationCancelled
				msg := "generation cancelled"
				if errors.Is(genCtx.Err(), context.DeadlineExceeded) {
					code = provider.CodeProviderTimeout
					msg = "generation timed out"
					cb.RecordFailure()
					s.updateProviderHealth(selectedTarget.Provider.Name(), cb)
				}
				errCode = code
				_ = send(generation.StreamEvent{
					Type: generation.EventGenerationFailed,
					Data: generation.FailedEventData{Code: code, Message: msg},
				})
				s.recordUsage(req.GenerationID, selectedTarget.Model.ModelID, selectedTarget.Provider.Name(), finishReason, u, providerReq, firstTokenMs, time.Since(start), errCode)
				return

			case ev, ok := <-upstreamCh:
				if !ok {
					s.recordUsage(req.GenerationID, selectedTarget.Model.ModelID, selectedTarget.Provider.Name(), finishReason, u, providerReq, firstTokenMs, time.Since(start), errCode)
					return
				}

				if ev.IsOutputEvent() && !hasOutput {
					hasOutput = true
					firstTokenMs = time.Since(start).Milliseconds()
				}

				if ev.Type == generation.EventGenerationCompleted {
					cb.RecordSuccess()
					s.providers.SetStatus(selectedTarget.Provider.Name(), provider.HealthAvailable)
					duration := time.Since(start)
					if data, ok := ev.Data.(generation.CompletedEventData); ok {
						data.DurationMs = duration.Milliseconds()
						finishReason = data.FinishReason
						u = data.Usage
						providerReq = data.ProviderRequestID
						ev.Data = data
					}
					_ = send(ev)
					s.recordUsage(req.GenerationID, selectedTarget.Model.ModelID, selectedTarget.Provider.Name(), finishReason, u, providerReq, firstTokenMs, duration, "")
					return
				}

				if ev.Type == generation.EventGenerationFailed {
					if data, ok := ev.Data.(generation.FailedEventData); ok {
						errCode = data.Code
					}
					// Once any output chunk has been emitted, never silently switch providers mid-stream.
					if errCode != provider.CodeGenerationCancelled {
						cb.RecordFailure()
						s.updateProviderHealth(selectedTarget.Provider.Name(), cb)
					}
					_ = send(ev)
					s.recordUsage(req.GenerationID, selectedTarget.Model.ModelID, selectedTarget.Provider.Name(), finishReason, u, providerReq, firstTokenMs, time.Since(start), errCode)
					return
				}

				if !send(ev) {
					s.recordUsage(req.GenerationID, selectedTarget.Model.ModelID, selectedTarget.Provider.Name(), finishReason, u, providerReq, firstTokenMs, time.Since(start), provider.CodeGenerationCancelled)
					return
				}
			}
		}
	}()

	return out, nil
}

func (s *Service) validateRequest(req *generation.GenerateRequest) error {
	if req == nil {
		return provider.NewError(provider.CodeInvalidRequest, "request body is required")
	}
	if strings.TrimSpace(req.GenerationID) == "" {
		req.GenerationID = generateID()
	}
	if len(req.Messages) == 0 {
		return provider.NewError(provider.CodeInvalidRequest, "messages must not be empty")
	}

	for _, m := range req.Messages {
		switch m.Role {
		case generation.RoleSystem, generation.RoleDeveloper, generation.RoleUser, generation.RoleAssistant, generation.RoleTool:
		default:
			return provider.NewError(provider.CodeInvalidRequest, fmt.Sprintf("unsupported message role %q", m.Role))
		}
		if m.Role == generation.RoleTool {
			if m.ToolResult == nil || strings.TrimSpace(m.ToolResult.ToolCallID) == "" {
				return provider.NewError(provider.CodeInvalidRequest, "tool messages require tool_result with tool_call_id")
			}
			continue
		}
		if len(m.Content) == 0 && len(m.ToolCalls) == 0 {
			return provider.NewError(provider.CodeInvalidRequest, "message content must not be empty")
		}
		for _, p := range m.Content {
			switch p.Type {
			case multimodal.TypeText, multimodal.TypeImageURL, multimodal.TypeImageData, multimodal.TypeFileReference:
			default:
				return provider.NewError(provider.CodeInvalidRequest, fmt.Sprintf("unsupported content type %q", p.Type))
			}
		}
	}

	if req.Parameters.Temperature != nil && (*req.Parameters.Temperature < 0 || *req.Parameters.Temperature > 2) {
		return provider.NewError(provider.CodeInvalidRequest, "temperature must be between 0 and 2")
	}
	if req.Parameters.TopP != nil && (*req.Parameters.TopP <= 0 || *req.Parameters.TopP > 1) {
		return provider.NewError(provider.CodeInvalidRequest, "top_p must be in (0, 1]")
	}
	if req.Parameters.MaxOutputTokens != nil && *req.Parameters.MaxOutputTokens <= 0 {
		return provider.NewError(provider.CodeInvalidRequest, "max_output_tokens must be greater than zero")
	}
	if req.Parameters.ResponseFormat != nil &&
		req.Parameters.ResponseFormat.Type != generation.ResponseFormatText &&
		req.Parameters.ResponseFormat.Type != generation.ResponseFormatJSON {
		return provider.NewError(provider.CodeInvalidRequest, fmt.Sprintf("unsupported response_format %q", req.Parameters.ResponseFormat.Type))
	}

	for _, t := range req.Tools {
		if t.Type != "function" || strings.TrimSpace(t.Name) == "" {
			return provider.NewError(provider.CodeInvalidRequest, "tools must have type 'function' and a non-empty name")
		}
	}

	return nil
}

func (s *Service) acquireSlot(ctx context.Context) (func(), error) {
	select {
	case s.semaphore <- struct{}{}:
		return func() { <-s.semaphore }, nil
	case <-ctx.Done():
		return nil, provider.NewError(provider.CodeGenerationCancelled, "generation cancelled while waiting for capacity")
	default:
		return nil, provider.NewError(provider.CodeProviderRateLimited, "gateway max concurrent generations reached")
	}
}

func (s *Service) shouldRetry(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	return provider.IsRetryable(err)
}

func (s *Service) breakerFor(name string) *resilience.CircuitBreaker {
	s.cbMu.Lock()
	defer s.cbMu.Unlock()
	cb, ok := s.breakers[name]
	if !ok {
		cb = resilience.NewCircuitBreaker(s.cfg.CircuitBreakerFailureThreshold, s.cfg.CircuitBreakerRecoveryTimeout)
		s.breakers[name] = cb
	}
	return cb
}

func (s *Service) updateProviderHealth(name string, cb *resilience.CircuitBreaker) {
	switch cb.State() {
	case resilience.StateOpen:
		s.providers.SetStatus(name, provider.HealthUnavailable)
	case resilience.StateHalfOpen:
		s.providers.SetStatus(name, provider.HealthDegraded)
	default:
		if cb.Failures() > 0 {
			s.providers.SetStatus(name, provider.HealthDegraded)
		} else {
			s.providers.SetStatus(name, provider.HealthAvailable)
		}
	}
}

func (s *Service) recordUsage(
	generationID, modelID, providerName, finishReason string,
	u *generation.Usage,
	providerReqID string,
	firstTokenMs int64,
	duration time.Duration,
	errorCode string,
) {
	ev := usage.Event{
		GenerationID:      generationID,
		ModelID:           modelID,
		Provider:          providerName,
		FinishReason:      finishReason,
		ProviderRequestID: providerReqID,
		FirstTokenMs:      firstTokenMs,
		DurationMs:        duration.Milliseconds(),
		ErrorCode:         errorCode,
		Timestamp:         time.Now().UTC(),
	}
	if u != nil {
		ev.InputTokens = u.InputTokens
		ev.OutputTokens = u.OutputTokens
		ev.TotalTokens = u.TotalTokens
	}
	s.usage.Record(ev)
}

func requiredCapabilities(req *generation.GenerateRequest, stream bool) model.RequiredCapabilities {
	return model.RequiredCapabilities{
		Streaming: stream,
		Vision:    req.HasVisionInput(),
		Tools:     req.HasTools(),
		JSONMode:  req.WantsJSONMode(),
	}
}

func generateID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "gen_" + hex.EncodeToString(b[:])
}
