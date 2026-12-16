package ptb

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// BatchItem is one sub-request of POST /batch or POST /quota/estimate. Path is a /v1 path
// without query string (e.g. "/stocks/BBCA/quote"); Params are its query parameters.
type BatchItem struct {
	ID     string   `json:"id"` // Unique within the request, max 64 characters
	Path   string   `json:"path"`
	Params ParamMap `json:"params,omitempty"`
}

// BatchRequest is the body of POST /batch.
type BatchRequest struct {
	Items []BatchItem `json:"items"`
	// MaxCredits rejects the whole batch (HTTP 402 max_credits_exceeded) when the estimated
	// maximum cost is higher. 0 = no cap.
	MaxCredits int64 `json:"max_credits,omitempty"`
}

// QuotaEstimateRequest is the body of POST /quota/estimate (max 50 items).
type QuotaEstimateRequest struct {
	Items []BatchItem `json:"items"`
}

// Batch statuses (BatchResult.Status).
const (
	BatchComplete = "COMPLETE" // every item succeeded
	BatchPartial  = "PARTIAL"  // some items failed (failed items cost 0 Kredit)
	BatchFailed   = "FAILED"   // every item failed
)

// BatchResult is the response of POST /batch (the server sends it without a "data" envelope;
// the SDK exposes it as Response.Data; Response.Billing holds the summed cost).
type BatchResult struct {
	Status  string            `json:"status"` // BatchComplete, BatchPartial or BatchFailed
	Results []BatchItemResult `json:"results"`
}

// BatchItemResult is the outcome of one BatchItem, in request order.
type BatchItemResult struct {
	ID             string          `json:"id"`
	Status         int             `json:"status"` // HTTP status of the sub-request
	CreditsCharged int64           `json:"credits_charged"`
	Data           json.RawMessage `json:"data,omitempty"` // Same shape as the endpoint's "data"; see Decode
	Meta           *Meta           `json:"meta,omitempty"`
	Error          *BatchItemError `json:"error,omitempty"` // Set when Status >= 300
}

// BatchItemError is the error object of a failed BatchItemResult.
type BatchItemError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	DocsURL string `json:"docs_url,omitempty"`
}

// Err returns the item's failure as an *APIError (matching the sentinel errors), or nil.
func (r BatchItemResult) Err() error {
	if r.Status < 300 && r.Error == nil {
		return nil
	}
	e := &APIError{Status: r.Status}
	if r.Error != nil {
		e.Code, e.Message, e.DocsURL = r.Error.Code, r.Error.Message, r.Error.DocsURL
	}
	return e
}

// Decode unmarshals the item's data into v, e.g. a *StocksSymbolQuoteData. It returns Err()
// for failed items.
func (r BatchItemResult) Decode(v any) error {
	if err := r.Err(); err != nil {
		return err
	}
	if len(r.Data) == 0 {
		return errors.New("ptb: batch item " + r.ID + " has no data")
	}
	return json.Unmarshal(r.Data, v)
}

// ParamMap holds batch item query parameters. It is a map[string]string, so
// map literals still work; when decoding JSON it also accepts numbers and
// booleans (the API takes "limit": 1000 the same as "limit": "1000").
type ParamMap map[string]string

// UnmarshalJSON accepts string, number and boolean values.
func (m *ParamMap) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	out := make(ParamMap, len(raw))
	for k, v := range raw {
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			out[k] = s
			continue
		}
		var n json.Number
		if err := json.Unmarshal(v, &n); err == nil {
			out[k] = n.String()
			continue
		}
		var bv bool
		if err := json.Unmarshal(v, &bv); err != nil {
			return fmt.Errorf("ptb: params.%s must be a string, number or boolean", k)
		}
		out[k] = strconv.FormatBool(bv)
	}
	*m = out
	return nil
}
