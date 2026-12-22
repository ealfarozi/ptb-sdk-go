// Package ptb is the official Go SDK for the PTB Public API: Indonesia Stock
// Exchange (IDX/BEI) data and analytics over REST and WebSocket.
//
//	c, err := ptb.New() // reads PTB_API_KEY
//	q, err := c.Stocks.Quote(ctx, "BBCA", nil)
//	fmt.Println(q.Data.Last, q.Billing.CreditsCharged)
//
// # Dates and times
//
// Dates and times are plain strings, by design and permanently (this will not change in v1):
// dates are "YYYY-MM-DD" exchange dates in WIB (Asia/Jakarta, UTC+7) and timestamps are
// ISO 8601 with offset (e.g. "2026-12-02T15:37:00+07:00"). Pass dates the same way in params.
// Parse with time.Parse(time.DateOnly, s) or time.Parse(time.RFC3339, s) when needed.
//
// # Retries and timeouts
//
// HTTP 202, 429, 500, 502, 503, 504 and network errors are retried with jittered backoff
// (Retry-After wins). HTTP 503 with code "preparing" means the data is being prepared; once
// retries run out it matches ErrDataPreparing instead of ErrServer. Each attempt has its own
// timeout (WithTimeout, default 30s); the ctx bounds the whole call.
package ptb

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Version of this SDK.
const Version = "0.5.1"

// DefaultBaseURL is the production REST base URL.
const DefaultBaseURL = "https://api.papertobillion.com/v1"

// Client calls the PTB Public API. It is safe for concurrent use.
type Client struct {
	services
	apiKey      string
	baseURL     string
	http        *http.Client
	maxRetries  int
	timeout     time.Duration
	backoffBase time.Duration
	backoffMax  time.Duration
	userAgent   string
	headers     http.Header
	sleep       func(context.Context, time.Duration) error
}

// Option configures a Client.
type Option func(*Client)

// WithAPIKey sets the API key (default: $PTB_API_KEY).
func WithAPIKey(k string) Option { return func(c *Client) { c.apiKey = k } }

// WithBaseURL overrides the base URL (default: $PTB_BASE_URL or DefaultBaseURL).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") } }

// WithHTTPClient sets the underlying *http.Client (proxies, transports). The per-attempt
// WithTimeout still applies on top of any Timeout set on h.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithTimeout sets the timeout of each attempt (request plus reading the body; default 30s,
// 0 disables). Retries get a fresh timeout; the ctx passed to a call bounds the whole call.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithMaxRetries sets retries for 202/429/5xx/network errors (default 3). HTTP 202 (accepted,
// still processing) is retried with backoff and is never surfaced as success.
func WithMaxRetries(n int) Option { return func(c *Client) { c.maxRetries = n } }

// WithBackoff sets base and max backoff (default 500ms, 30s). Retry-After always wins.
func WithBackoff(base, max time.Duration) Option {
	return func(c *Client) { c.backoffBase, c.backoffMax = base, max }
}

// WithHeader adds a header to every request.
func WithHeader(k, v string) Option { return func(c *Client) { c.headers.Set(k, v) } }

// WithUserAgent overrides the User-Agent.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// New creates a client.
func New(opts ...Option) (*Client, error) {
	c := &Client{
		apiKey:      os.Getenv("PTB_API_KEY"),
		baseURL:     DefaultBaseURL,
		http:        &http.Client{},
		maxRetries:  3,
		timeout:     30 * time.Second,
		backoffBase: 500 * time.Millisecond,
		backoffMax:  30 * time.Second,
		userAgent:   "ptb-sdk-go/" + Version,
		headers:     http.Header{},
		sleep:       sleepCtx,
	}
	if u := os.Getenv("PTB_BASE_URL"); u != "" {
		c.baseURL = strings.TrimRight(u, "/")
	}
	for _, o := range opts {
		o(c)
	}
	if c.apiKey == "" {
		return nil, ErrMissingAPIKey
	}
	c.initServices()
	return c, nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Billing is the response "billing" block plus the credit headers.
type Billing struct {
	CreditsCharged  *int64 `json:"credits_charged,omitempty"`
	BalanceAfter    *int64 `json:"balance_after,omitempty"`
	Free            *bool  `json:"free,omitempty"`
	Rule            string `json:"rule,omitempty"`
	HeaderCharged   *int64 `json:"-"` // X-PTB-Credits-Charged
	HeaderRemaining *int64 `json:"-"` // X-PTB-Credits-Remaining
}

// Meta is the response "meta" block.
type Meta struct {
	Symbol        string  `json:"symbol,omitempty"`
	Date          string  `json:"date,omitempty"`
	SessionStatus string  `json:"session_status,omitempty"`
	Limit         int64   `json:"limit,omitempty"`
	Returned      int64   `json:"returned,omitempty"`
	NextCursor    *string `json:"next_cursor,omitempty"`
	HasMore       *bool   `json:"has_more,omitempty"`
	SchemaVersion string  `json:"schema_version,omitempty"`
	// LiveWindow is set for today's session on the trade endpoints (trades, trades/summary,
	// orderflow, big-trades, volume-profile, auction, flow-summary, pressure). Each hit uses
	// at most 1,000 trades and costs 5 Kredit; fetch older trades by passing
	// before_seq = LiveWindow.NextBeforeSeq (5 Kredit per page).
	LiveWindow *LiveWindow `json:"live_window,omitempty"`
}

// LiveWindow describes the trades used by one live (today's session) hit.
type LiveWindow struct {
	FromSeq       int64  `json:"from_seq"`
	ToSeq         int64  `json:"to_seq"`
	Trades        int64  `json:"trades"`
	SessionTrades int64  `json:"session_trades"`
	HasOlder      bool   `json:"has_older"`
	NextBeforeSeq *int64 `json:"next_before_seq"`
}

// Next returns the cursor for the next page, or "" when there is none.
func (m Meta) Next() string {
	if m.HasMore != nil && !*m.HasMore {
		return ""
	}
	if m.NextCursor == nil {
		return ""
	}
	return *m.NextCursor
}

// RateLimit holds the RateLimit-* headers.
type RateLimit struct {
	Limit, Remaining, Reset *int64
}

// Response is a decoded API response. Data is the zero value when NotModified (HTTP 304, billed like a full response).
type Response[T any] struct {
	Data        T           `json:"data"`
	Meta        Meta        `json:"meta"`
	Billing     Billing     `json:"billing"`
	RequestID   string      `json:"request_id"`
	RateLimit   RateLimit   `json:"-"`
	ETag        string      `json:"-"`
	Status      int         `json:"-"`
	NotModified bool        `json:"-"`
	Header      http.Header `json:"-"`
}

type reqOpts struct {
	ifNoneMatch    string
	idempotencyKey string
}

// RequestOption tunes a single call.
type RequestOption func(*reqOpts)

// IfNoneMatch sends If-None-Match; a 304 is billed like a full response and sets Response.NotModified.
func IfNoneMatch(etag string) RequestOption { return func(o *reqOpts) { o.ifNoneMatch = etag } }

// IdempotencyKey sets the POST Idempotency-Key (generated automatically when omitted).
func IdempotencyKey(k string) RequestOption { return func(o *reqOpts) { o.idempotencyKey = k } }

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func retryable(status int) bool {
	return status == 202 || status == 429 || status == 500 || status == 502 || status == 503 || status == 504
}

func parseRetryAfter(v string) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if s, err := strconv.ParseFloat(v, 64); err == nil {
		return time.Duration(math.Max(0, s) * float64(time.Second)), true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t)), true
	}
	return 0, false
}

func (c *Client) backoff(attempt int, ra string) time.Duration {
	if d, ok := parseRetryAfter(ra); ok {
		return d
	}
	d := float64(c.backoffBase) * math.Pow(2, float64(attempt))
	d = math.Min(d, float64(c.backoffMax))
	return time.Duration(d * (0.5 + mrand.Float64()/2))
}

func headerInt(h http.Header, k string) *int64 {
	v := h.Get(k)
	if v == "" {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

// Raw performs an authenticated request and returns the unparsed response. No retries and no
// WithTimeout (the caller owns the body); bound it with ctx.
func (c *Client) Raw(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	req, err := c.newRequest(ctx, method, path, query, nil, &reqOpts{idempotencyKey: newUUID()})
	if err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

func (c *Client) newRequest(ctx context.Context, method, path string, query url.Values, body []byte, o *reqOpts) (*http.Request, error) {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	for k, v := range c.headers {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json")
	}
	// One key per logical call (GET included), reused on every retry of that call.
	req.Header.Set("Idempotency-Key", o.idempotencyKey)
	if o.ifNoneMatch != "" {
		req.Header.Set("If-None-Match", o.ifNoneMatch)
	}
	return req, nil
}

// Do calls any /v1 path and decodes "data" into T (useful for endpoints newer than this SDK).
func Do[T any](c *Client, ctx context.Context, method, path string, query url.Values, body any, opts ...RequestOption) (*Response[T], error) {
	return do[T](c, ctx, method, path, query, body, opts...)
}

func do[T any](c *Client, ctx context.Context, method, path string, query url.Values, body any, opts ...RequestOption) (*Response[T], error) {
	o := &reqOpts{}
	for _, f := range opts {
		f(o)
	}
	if o.idempotencyKey == "" {
		o.idempotencyKey = newUUID()
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		out, retryAfter, retry, err := attemptOnce[T](c, ctx, method, path, query, payload, o, attempt < c.maxRetries)
		if !retry {
			return out, err
		}
		if err := c.sleep(ctx, c.backoff(attempt, retryAfter)); err != nil {
			return nil, err
		}
	}
}

// attemptOnce runs one HTTP attempt under the per-attempt timeout. retry reports whether the
// caller should back off and try again (only when canRetry).
func attemptOnce[T any](c *Client, ctx context.Context, method, path string, query url.Values, payload []byte, o *reqOpts, canRetry bool) (out *Response[T], retryAfter string, retry bool, err error) {
	actx := ctx
	if c.timeout > 0 {
		var cancel context.CancelFunc
		actx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	req, err := c.newRequest(actx, method, path, query, payload, o)
	if err != nil {
		return nil, "", false, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", false, ctx.Err()
		}
		if canRetry {
			return nil, "", true, nil
		}
		return nil, "", false, &ConnectionError{Err: err}
	}
	if retryable(res.StatusCode) && canRetry {
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return nil, res.Header.Get("Retry-After"), true, nil
	}
	out, err = parse[T](res)
	if err != nil && ctx.Err() != nil {
		return nil, "", false, ctx.Err()
	}
	return out, "", false, err
}

func parse[T any](res *http.Response) (*Response[T], error) {
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, &ConnectionError{Err: err}
	}
	h := res.Header
	out := &Response[T]{Status: res.StatusCode, ETag: h.Get("ETag"), Header: h, RequestID: h.Get("X-Request-Id")}
	out.RateLimit = RateLimit{headerInt(h, "RateLimit-Limit"), headerInt(h, "RateLimit-Remaining"), headerInt(h, "RateLimit-Reset")}
	setBillingHeaders := func() {
		out.Billing.HeaderCharged = headerInt(h, "X-PTB-Credits-Charged")
		out.Billing.HeaderRemaining = headerInt(h, "X-PTB-Credits-Remaining")
	}
	if res.StatusCode == http.StatusNotModified {
		out.NotModified = true
		setBillingHeaders()
		return out, nil
	}
	var probe struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			DocsURL string `json:"docs_url"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal(raw, &probe)
	if res.StatusCode >= 400 || (res.StatusCode == 202 && probe.Error != nil) {
		e := &APIError{Status: res.StatusCode, RequestID: out.RequestID, Body: raw, Message: fmt.Sprintf("HTTP %d", res.StatusCode)}
		if probe.Error != nil {
			e.Code, e.Message, e.DocsURL = probe.Error.Code, probe.Error.Message, probe.Error.DocsURL
		}
		if probe.RequestID != "" {
			e.RequestID = probe.RequestID
		}
		if d, ok := parseRetryAfter(h.Get("Retry-After")); ok {
			e.RetryAfter = d
		}
		return nil, e
	}
	rid := out.RequestID
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("ptb: decode response: %w", err)
	}
	// POST /batch answers {status, results, billing} without a "data" envelope.
	if br, ok := any(&out.Data).(*BatchResult); ok {
		if err := json.Unmarshal(raw, br); err != nil {
			return nil, fmt.Errorf("ptb: decode response: %w", err)
		}
	}
	if out.RequestID == "" {
		out.RequestID = rid
	}
	setBillingHeaders()
	return out, nil
}

func paginate[T any](c *Client, ctx context.Context, path string, query url.Values, opts ...RequestOption) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		for {
			res, err := do[[]T](c, ctx, http.MethodGet, path, q, nil, opts...)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, row := range res.Data {
				if !yield(row, nil) {
					return
				}
			}
			next := res.Meta.Next()
			if next == "" {
				return
			}
			q.Set("cursor", next)
		}
	}
}

func setString(v url.Values, k, s string) {
	if s != "" {
		v.Set(k, s)
	}
}
func setInt(v url.Values, k string, n *int64) {
	if n != nil {
		v.Set(k, strconv.FormatInt(*n, 10))
	}
}
func setFloat(v url.Values, k string, f *float64) {
	if f != nil {
		v.Set(k, strconv.FormatFloat(*f, 'f', -1, 64))
	}
}
func setBool(v url.Values, k string, b *bool) {
	if b != nil {
		v.Set(k, strconv.FormatBool(*b))
	}
}

// Int returns a pointer to n (for optional integer params).
func Int(n int64) *int64 { return &n }

// Float returns a pointer to f (for optional number params).
func Float(f float64) *float64 { return &f }

// Bool returns a pointer to b (for optional boolean params).
func Bool(b bool) *bool { return &b }
