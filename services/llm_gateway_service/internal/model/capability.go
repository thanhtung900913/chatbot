package model

const (
	CapabilityStreaming = "streaming"
	CapabilityVision    = "vision"
	CapabilityTools     = "tools"
	CapabilityJSONMode  = "json_mode"
)

// RequiredCapabilities lists capabilities requested by a generation call.
type RequiredCapabilities struct {
	Streaming bool
	Vision    bool
	Tools     bool
	JSONMode  bool
}

func (m Model) Supports(capName string) bool {
	switch capName {
	case CapabilityStreaming:
		return m.SupportsStreaming
	case CapabilityVision:
		return m.SupportsVision
	case CapabilityTools:
		return m.SupportsTools
	case CapabilityJSONMode:
		return m.SupportsJSONMode
	default:
		return false
	}
}

// ValidateCapabilities returns the first missing capability name and false if unsupported.
func (m Model) ValidateCapabilities(req RequiredCapabilities) (string, bool) {
	if req.Streaming && !m.SupportsStreaming {
		return CapabilityStreaming, false
	}
	if req.Vision && !m.SupportsVision {
		return CapabilityVision, false
	}
	if req.Tools && !m.SupportsTools {
		return CapabilityTools, false
	}
	if req.JSONMode && !m.SupportsJSONMode {
		return CapabilityJSONMode, false
	}
	return "", true
}
