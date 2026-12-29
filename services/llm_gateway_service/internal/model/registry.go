package model

import (
	"sort"
	"strings"
	"sync"
)

// ListFilter filters models returned by Registry.List.
type ListFilter struct {
	Provider   string
	Enabled    *bool
	Capability string
}

// Registry stores the static MVP model catalog.
type Registry struct {
	mu           sync.RWMutex
	models       map[string]Model
	defaultModel string
}

func NewRegistry(defaultModel string, models []Model) *Registry {
	r := &Registry{
		models:       make(map[string]Model, len(models)),
		defaultModel: strings.TrimSpace(defaultModel),
	}
	for _, m := range models {
		r.models[m.ModelID] = m
	}
	return r
}

func (r *Registry) DefaultModelID() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.defaultModel
}

func (r *Registry) Get(modelID string) (Model, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.models[modelID]
	return m, ok
}

func (r *Registry) List(filter ListFilter) []Model {
	r.mu.RLock()
	defer r.mu.RUnlock()

	providerFilter := strings.ToLower(strings.TrimSpace(filter.Provider))
	capFilter := strings.ToLower(strings.TrimSpace(filter.Capability))

	result := make([]Model, 0, len(r.models))
	for _, m := range r.models {
		if providerFilter != "" && strings.ToLower(m.Provider) != providerFilter {
			continue
		}
		if filter.Enabled != nil && m.Enabled != *filter.Enabled {
			continue
		}
		if capFilter != "" && !m.Supports(capFilter) {
			continue
		}
		result = append(result, m)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ModelID < result[j].ModelID
	})
	return result
}

// DefaultModels returns a starter catalog covering OpenAI, Anthropic, and Gemini.
// Model IDs are resolved against enabled providers at runtime.
func DefaultModels(openAIEnabled, anthropicEnabled, geminiEnabled bool) []Model {
	return []Model{
		{
			ModelID:           "gpt-4o-mini",
			Provider:          "openai",
			ProviderModelID:   "gpt-4o-mini",
			DisplayName:       "GPT-4o Mini",
			Enabled:           openAIEnabled,
			ContextWindow:     128000,
			MaxOutputTokens:   16384,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  true,
		},
		{
			ModelID:           "gpt-4o",
			Provider:          "openai",
			ProviderModelID:   "gpt-4o",
			DisplayName:       "GPT-4o",
			Enabled:           openAIEnabled,
			ContextWindow:     128000,
			MaxOutputTokens:   16384,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  true,
		},
		{
			ModelID:           "claude-3-5-sonnet",
			Provider:          "anthropic",
			ProviderModelID:   "claude-3-5-sonnet-latest",
			DisplayName:       "Claude 3.5 Sonnet",
			Enabled:           anthropicEnabled,
			ContextWindow:     200000,
			MaxOutputTokens:   8192,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  false,
		},
		{
			ModelID:           "claude-3-5-haiku",
			Provider:          "anthropic",
			ProviderModelID:   "claude-3-5-haiku-latest",
			DisplayName:       "Claude 3.5 Haiku",
			Enabled:           anthropicEnabled,
			ContextWindow:     200000,
			MaxOutputTokens:   8192,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  false,
		},
		{
			ModelID:           "gemini-2.0-flash",
			Provider:          "gemini",
			ProviderModelID:   "gemini-2.0-flash",
			DisplayName:       "Gemini 2.0 Flash",
			Enabled:           geminiEnabled,
			ContextWindow:     1048576,
			MaxOutputTokens:   8192,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  true,
		},
		{
			ModelID:           "gemini-2.0-pro",
			Provider:          "gemini",
			ProviderModelID:   "gemini-2.0-pro-exp-02-05",
			DisplayName:       "Gemini 2.0 Pro",
			Enabled:           geminiEnabled,
			ContextWindow:     2097152,
			MaxOutputTokens:   8192,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  true,
		},
	}
}
