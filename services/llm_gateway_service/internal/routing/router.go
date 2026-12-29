package routing

import (
	"fmt"
	"strings"

	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/provider"
)

// Target represents a validated (model, provider) execution candidate.
type Target struct {
	Model    model.Model
	Provider provider.Provider
}

// Router resolves internal model IDs to primary and fallback provider targets.
type Router struct {
	models    *model.Registry
	providers *provider.Registry
	policy    *FallbackPolicy
}

func NewRouter(models *model.Registry, providers *provider.Registry, policy *FallbackPolicy) *Router {
	return &Router{
		models:    models,
		providers: providers,
		policy:    policy,
	}
}

// Resolve returns an ordered slice of targets starting with the primary model
// followed by compatible enabled fallback models.
func (r *Router) Resolve(requestedModelID string, caps model.RequiredCapabilities) ([]Target, error) {
	modelID := strings.TrimSpace(requestedModelID)
	if modelID == "" {
		modelID = r.models.DefaultModelID()
	}
	if modelID == "" {
		return nil, provider.NewError(provider.CodeModelNotFound, "no model specified and no default model configured")
	}

	primaryModel, ok := r.models.Get(modelID)
	if !ok {
		return nil, provider.NewError(provider.CodeModelNotFound, fmt.Sprintf("model %q not found", modelID))
	}
	if !primaryModel.Enabled {
		return nil, provider.NewError(provider.CodeModelDisabled, fmt.Sprintf("model %q is disabled", modelID))
	}
	if missing, ok := primaryModel.ValidateCapabilities(caps); !ok {
		return nil, provider.NewError(
			provider.CodeUnsupportedCap,
			fmt.Sprintf("model %q does not support capability %q", modelID, missing),
		)
	}

	primaryProvider, ok := r.providers.Get(primaryModel.Provider)
	if !ok {
		return nil, provider.NewProviderError(
			provider.CodeProviderUnavailable,
			primaryModel.Provider,
			fmt.Sprintf("provider %q is not available", primaryModel.Provider),
			503,
			false,
			nil,
		)
	}

	targets := []Target{{Model: primaryModel, Provider: primaryProvider}}

	for _, fbID := range r.policy.FallbacksFor(primaryModel.ModelID) {
		fbModel, ok := r.models.Get(fbID)
		if !ok || !fbModel.Enabled {
			continue
		}
		if _, ok := fbModel.ValidateCapabilities(caps); !ok {
			continue
		}
		fbProvider, ok := r.providers.Get(fbModel.Provider)
		if !ok {
			continue
		}
		targets = append(targets, Target{Model: fbModel, Provider: fbProvider})
	}

	return targets, nil
}
