package ptb

import (
	"errors"
	"fmt"
	"time"
)

// Error codes from the PTB Public API error catalog.
const (
	CodeInvalidParams       = "invalid_params"
	CodeRangeTooLarge       = "range_too_large"
	CodeUnauthorized        = "unauthorized"
	CodeInsufficientCredits = "insufficient_credits"
	CodeSymbolNotFound      = "symbol_not_found"
	CodeRateLimited         = "rate_limited"
	CodeDataPreparing       = "preparing" // HTTP 503 while data is being prepared
	// CodeDataPreparingLegacy is the code older servers sent with HTTP 202.
	CodeDataPreparingLegacy = "data_preparing"
)

// Sentinel errors; match with errors.Is(err, ptb.ErrInsufficientCredits).
var (
	ErrInvalidParams       = errors.New("ptb: invalid_params")
	ErrRangeTooLarge       = errors.New("ptb: range_too_large")
	ErrUnauthorized        = errors.New("ptb: unauthorized")
	ErrInsufficientCredits = errors.New("ptb: insufficient_credits")
	ErrNotFound            = errors.New("ptb: not_found")
	ErrSymbolNotFound      = errors.New("ptb: symbol_not_found")
	ErrRateLimited         = errors.New("ptb: rate_limited")
	ErrDataPreparing       = errors.New("ptb: preparing")
	ErrServer              = errors.New("ptb: server_error")
	ErrMissingAPIKey       = errors.New("ptb: API key missing: use WithAPIKey or set PTB_API_KEY")
)

// APIError is returned when the API answers with {"error": {...}, "request_id": ...}.
// Use errors.As to read it, or errors.Is with the sentinel errors above.
type APIError struct {
	Status     int
	Code       string
	Message    string
	DocsURL    string
	RequestID  string
	RetryAfter time.Duration
	Body       []byte
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("ptb: [%d %s] %s", e.Status, e.Code, e.Message)
	if e.RequestID != "" {
		s += " (request_id=" + e.RequestID + ")"
	}
	return s
}

// Is lets errors.Is match the sentinel for the error code (and its parent class).
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrInvalidParams:
		return e.Code == CodeInvalidParams || e.Code == CodeRangeTooLarge || (e.Status == 400 && e.Code == "")
	case ErrRangeTooLarge:
		return e.Code == CodeRangeTooLarge
	case ErrUnauthorized:
		return e.Code == CodeUnauthorized || e.Status == 401
	case ErrInsufficientCredits:
		return e.Code == CodeInsufficientCredits || e.Status == 402
	case ErrNotFound:
		return e.Status == 404 || e.Code == CodeSymbolNotFound
	case ErrSymbolNotFound:
		return e.Code == CodeSymbolNotFound
	case ErrRateLimited:
		return e.Code == CodeRateLimited || e.Status == 429
	case ErrDataPreparing:
		return e.Code == CodeDataPreparing || e.Code == CodeDataPreparingLegacy || e.Status == 202
	case ErrServer:
		return e.Status >= 500 && e.Code != CodeDataPreparing
	}
	return false
}

// ConnectionError wraps network failures after retries are exhausted.
type ConnectionError struct{ Err error }

func (e *ConnectionError) Error() string { return "ptb: connection: " + e.Err.Error() }
func (e *ConnectionError) Unwrap() error { return e.Err }
