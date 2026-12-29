package provider

import (
	"errors"
	"fmt"
	"net/http"
)

// Standardized error codes required by SRS FR-017.
const (
	CodeInvalidRequest      = "INVALID_REQUEST"
	CodeModelNotFound       = "MODEL_NOT_FOUND"
	CodeModelDisabled       = "MODEL_DISABLED"
	CodeUnsupportedCap      = "UNSUPPORTED_CAPABILITY"
	CodeProviderUnavailable = "PROVIDER_UNAVAILABLE"
	CodeProviderRateLimited = "PROVIDER_RATE_LIMITED"
	CodeProviderError       = "PROVIDER_ERROR"
	CodeProviderTimeout     = "PROVIDER_TIMEOUT"
	CodeContentTooLarge     = "CONTENT_TOO_LARGE"
	CodeGenerationCancelled = "GENERATION_CANCELLED"
	CodeInternalError       = "INTERNAL_ERROR"
)

// Error is the standardized error returned by the gateway and provider adapters.
type Error struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Provider   string `json:"provider,omitempty"`
	StatusCode int    `json:"-"`
	Retryable  bool   `json:"-"`
	Cause      error  `json:"-"`
}

func (e *Error) Error() string {
	if e.Provider != "" {
		return fmt.Sprintf("%s (%s): %s", e.Code, e.Provider, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

func NewError(code, message string) *Error {
	return &Error{
		Code:    code,
		Message: message,
	}
}

func NewProviderError(code, providerName, message string, statusCode int, retryable bool, cause error) *Error {
	return &Error{
		Code:       code,
		Message:    message,
		Provider:   providerName,
		StatusCode: statusCode,
		Retryable:  retryable,
		Cause:      cause,
	}
}

// FromHTTPStatus maps an upstream provider HTTP status code to a standardized Error.
func FromHTTPStatus(providerName string, statusCode int, message string) *Error {
	if message == "" {
		message = http.StatusText(statusCode)
	}
	switch statusCode {
	case http.StatusBadRequest:
		return NewProviderError(CodeInvalidRequest, providerName, message, statusCode, false, nil)
	case http.StatusRequestEntityTooLarge:
		return NewProviderError(CodeContentTooLarge, providerName, message, statusCode, false, nil)
	case http.StatusUnauthorized, http.StatusForbidden:
		return NewProviderError(CodeProviderError, providerName, "provider authentication or authorization failed", statusCode, false, nil)
	case http.StatusTooManyRequests:
		return NewProviderError(CodeProviderRateLimited, providerName, message, statusCode, true, nil)
	case http.StatusGatewayTimeout, http.StatusRequestTimeout:
		return NewProviderError(CodeProviderTimeout, providerName, message, statusCode, true, nil)
	case http.StatusBadGateway, http.StatusServiceUnavailable:
		return NewProviderError(CodeProviderUnavailable, providerName, message, statusCode, true, nil)
	case http.StatusInternalServerError:
		return NewProviderError(CodeProviderError, providerName, message, statusCode, true, nil)
	default:
		retryable := statusCode >= 500
		return NewProviderError(CodeProviderError, providerName, message, statusCode, retryable, nil)
	}
}

func AsError(err error) (*Error, bool) {
	var pe *Error
	if errors.As(err, &pe) {
		return pe, true
	}
	return nil, false
}

func IsRetryable(err error) bool {
	if pe, ok := AsError(err); ok {
		return pe.Retryable
	}
	return false
}

func CodeOf(err error) string {
	if pe, ok := AsError(err); ok {
		return pe.Code
	}
	return CodeInternalError
}

func HTTPStatusForCode(code string) int {
	switch code {
	case CodeInvalidRequest, CodeUnsupportedCap:
		return http.StatusBadRequest
	case CodeModelNotFound:
		return http.StatusNotFound
	case CodeModelDisabled:
		return http.StatusUnprocessableEntity
	case CodeContentTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeProviderRateLimited:
		return http.StatusTooManyRequests
	case CodeProviderError:
		return http.StatusBadGateway
	case CodeProviderUnavailable:
		return http.StatusServiceUnavailable
	case CodeProviderTimeout:
		return http.StatusGatewayTimeout
	case CodeGenerationCancelled:
		return 499 // Client Closed Request
	default:
		return http.StatusInternalServerError
	}
}
