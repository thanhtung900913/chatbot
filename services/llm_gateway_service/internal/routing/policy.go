package routing

// FallbackPolicy defines ordered fallback model IDs for each primary model ID.
type FallbackPolicy struct {
	fallbacks map[string][]string
}

func NewFallbackPolicy(rules map[string][]string) *FallbackPolicy {
	copied := make(map[string][]string, len(rules))
	for primary, list := range rules {
		cp := make([]string, len(list))
		copy(cp, list)
		copied[primary] = cp
	}
	return &FallbackPolicy{fallbacks: copied}
}

func DefaultFallbackPolicy() *FallbackPolicy {
	return NewFallbackPolicy(map[string][]string{
		"gpt-4o":            {"claude-3-5-sonnet", "gemini-2.0-pro"},
		"gpt-4o-mini":       {"gemini-2.0-flash", "claude-3-5-haiku"},
		"claude-3-5-sonnet": {"gpt-4o", "gemini-2.0-pro"},
		"claude-3-5-haiku":  {"gpt-4o-mini", "gemini-2.0-flash"},
		"gemini-2.0-flash":  {"gpt-4o-mini", "claude-3-5-haiku"},
		"gemini-2.0-pro":    {"gpt-4o", "claude-3-5-sonnet"},
	})
}

func (p *FallbackPolicy) FallbacksFor(modelID string) []string {
	if p == nil {
		return nil
	}
	return p.fallbacks[modelID]
}
