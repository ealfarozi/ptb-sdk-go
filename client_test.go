package ptb

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func newTest(t *testing.T, h http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(append([]Option{WithAPIKey("ptbk_test_dummy"), WithBaseURL(srv.URL), WithBackoff(0, 0)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func writeOK(w http.ResponseWriter, data any, meta map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-PTB-Credits-Charged", "1")
	w.Header().Set("X-PTB-Credits-Remaining", "99")
	w.Header().Set("ETag", `"abc"`)
	w.Header().Set("RateLimit-Remaining", "149")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": meta, "billing": map[string]any{"credits_charged": 1, "balance_after": 99, "free": false, "rule": "hit"}, "request_id": "req_1"})
}

func writeErr(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": "m", "docs_url": "https://d"}, "request_id": "req_9"})
}

func TestMissingKey(t *testing.T) {
	t.Setenv("PTB_API_KEY", "")
	if _, err := New(); !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("got %v", err)
	}
}

func TestEnvKeyBearerAndBilling(t *testing.T) {
	t.Setenv("PTB_API_KEY", "ptbk_test_env")
	var auth, uri string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, uri = r.Header.Get("Authorization"), r.URL.RequestURI()
		writeOK(w, map[string]any{"last": 9850}, nil)
	}))
	defer srv.Close()
	c, _ := New(WithBaseURL(srv.URL))
	r, err := c.Stocks.Quote(context.Background(), "BBCA", &StocksSymbolQuoteParams{Fields: "last"})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer ptbk_test_env" || uri != "/stocks/BBCA/quote?fields=last" {
		t.Fatalf("auth=%q uri=%q", auth, uri)
	}
	if r.Data.Last != 9850 || *r.Billing.CreditsCharged != 1 || *r.Billing.HeaderRemaining != 99 || r.ETag != `"abc"` || *r.RateLimit.Remaining != 149 || r.RequestID != "req_1" {
		t.Fatalf("bad response %+v", r)
	}
}

func TestRetryAfter429(t *testing.T) {
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		if n < 3 {
			w.Header().Set("Retry-After", "2")
			writeErr(w, 429, CodeRateLimited)
			return
		}
		writeOK(w, map[string]any{}, nil)
	})
	var slept []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	if _, err := c.Market.Flow(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if n != 3 || len(slept) != 2 || slept[0] != 2*time.Second {
		t.Fatalf("n=%d slept=%v", n, slept)
	}
}

func TestServerErrorExhaustsRetries(t *testing.T) {
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) { n++; writeErr(w, 503, "unavailable") }, WithMaxRetries(2))
	_, err := c.Market.Flow(context.Background(), nil)
	if !errors.Is(err, ErrServer) || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestDataPreparing202(t *testing.T) {
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			writeErr(w, 202, "")
			return
		}
		writeOK(w, []map[string]any{{"broker": "YP"}}, nil)
	})
	r, err := c.Stocks.BrokersInventory(context.Background(), "BBCA", nil)
	if err != nil || len(r.Data) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestPreparing503Retried(t *testing.T) {
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			writeErr(w, 503, CodeDataPreparing)
			return
		}
		writeOK(w, []map[string]any{{"broker": "YP"}}, nil)
	})
	r, err := c.Stocks.BrokersInventory(context.Background(), "BBCA", nil)
	if err != nil || len(r.Data) != 1 || n != 2 {
		t.Fatalf("n=%d %v %+v", n, err, r)
	}
}

func TestPreparing503Exhausted(t *testing.T) {
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		writeErr(w, 503, CodeDataPreparing)
	})
	_, err := c.Stocks.BrokersInventory(context.Background(), "BBCA", nil)
	var ae *APIError
	if !errors.Is(err, ErrDataPreparing) || errors.Is(err, ErrServer) || !errors.As(err, &ae) || ae.Status != 503 || n < 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestTypedErrors(t *testing.T) {
	cases := []struct {
		status int
		code   string
		want   error
	}{
		{400, CodeInvalidParams, ErrInvalidParams},
		{400, CodeRangeTooLarge, ErrRangeTooLarge},
		{400, CodeRangeTooLarge, ErrInvalidParams},
		{401, CodeUnauthorized, ErrUnauthorized},
		{402, CodeInsufficientCredits, ErrInsufficientCredits},
		{404, CodeSymbolNotFound, ErrSymbolNotFound},
		{404, "other", ErrNotFound},
		{429, CodeRateLimited, ErrRateLimited},
	}
	for _, tc := range cases {
		c := newTest(t, func(w http.ResponseWriter, r *http.Request) { writeErr(w, tc.status, tc.code) }, WithMaxRetries(0))
		_, err := c.Stocks.Quote(context.Background(), "XXXX", nil)
		var ae *APIError
		if !errors.Is(err, tc.want) || !errors.As(err, &ae) || ae.Code != tc.code || ae.RequestID != "req_9" || ae.DocsURL != "https://d" {
			t.Errorf("%d %s: %v", tc.status, tc.code, err)
		}
	}
}

func TestIdempotencyKeyStable(t *testing.T) {
	var keys []string
	var mu sync.Mutex
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		n := len(keys)
		mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		if string(b) != `{"items":[]}` {
			t.Errorf("body %s", b)
		}
		if n == 1 {
			writeErr(w, 500, "x")
			return
		}
		writeOK(w, map[string]any{"status": "COMPLETE"}, nil)
	})
	if _, err := c.Batch(context.Background(), BatchRequest{Items: []BatchItem{}}, nil); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("keys %v", keys)
	}
	_, _ = c.Batch(context.Background(), BatchRequest{Items: []BatchItem{}}, nil, IdempotencyKey("mine"))
	if keys[len(keys)-1] != "mine" {
		t.Fatal(keys)
	}
}

func TestGetIdempotencyKeyStable(t *testing.T) {
	var keys []string
	var mu sync.Mutex
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		n := len(keys)
		mu.Unlock()
		if n == 1 {
			writeErr(w, 503, "x")
			return
		}
		writeOK(w, map[string]any{}, nil)
	})
	if _, err := c.Account.Get(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("keys %v", keys)
	}
	_, _ = c.Account.Get(context.Background(), nil)
	if keys[2] == "" || keys[2] == keys[0] {
		t.Fatalf("new call must get a new key: %v", keys)
	}
	_, _ = Do[map[string]any](c, context.Background(), http.MethodGet, "/account", nil, nil, IdempotencyKey("mine"))
	if keys[len(keys)-1] != "mine" {
		t.Fatal(keys)
	}
}

func TestNotModified(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != `"abc"` {
			t.Error("missing If-None-Match")
		}
		w.Header().Set("X-PTB-Credits-Charged", "0")
		w.WriteHeader(304)
	})
	r, err := c.Market.NetFlow(context.Background(), nil, IfNoneMatch(`"abc"`))
	if err != nil || !r.NotModified || *r.Billing.HeaderCharged != 0 {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestPaginate(t *testing.T) {
	pages := map[string][2]any{"": {[]string{"a", "b"}, "c1"}, "c1": {[]string{"c"}, "c2"}, "c2": {[]string{"d"}, nil}}
	var seen []string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		cur := r.URL.Query().Get("cursor")
		seen = append(seen, cur+"|"+r.URL.Query().Get("date"))
		p := pages[cur]
		rows := []map[string]any{}
		for _, s := range p[0].([]string) {
			rows = append(rows, map[string]any{"side": s})
		}
		writeOK(w, rows, map[string]any{"next_cursor": p[1], "has_more": p[1] != nil})
	})
	var got []string
	for row, err := range c.Stocks.TradesIter(context.Background(), "BBCA", &StocksSymbolTradesParams{Date: "2026-11-26"}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, row.Side)
	}
	if len(got) != 4 || got[3] != "d" || len(seen) != 3 || seen[2] != "c2|2026-11-26" {
		t.Fatalf("got=%v seen=%v", got, seen)
	}
}

func TestConnectionError(t *testing.T) {
	c, _ := New(WithAPIKey("k"), WithBaseURL("http://127.0.0.1:1"), WithMaxRetries(1))
	c.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := c.Account.Get(context.Background(), nil)
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("got %v", err)
	}
}

func TestOperationsCount(t *testing.T) {
	if len(Operations) != 70 {
		t.Fatal(len(Operations))
	}
}

func TestBatchWithoutDataEnvelope(t *testing.T) {
	var body string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"PARTIAL","results":[{"id":"a","status":200,"credits_charged":1,"data":{"last":9850},"meta":{"symbol":"BBCA"}},{"id":"b","status":404,"credits_charged":0,"error":{"code":"symbol_not_found","message":"x"}}],"billing":{"credits_charged":1,"balance_after":9},"request_id":"req_b"}`))
	})
	res, err := c.Batch(context.Background(), BatchRequest{Items: []BatchItem{{ID: "a", Path: "/stocks/BBCA/quote", Params: map[string]string{"fields": "last"}}, {ID: "b", Path: "/stocks/ZZZZ/quote"}}, MaxCredits: 5}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if body != `{"items":[{"id":"a","path":"/stocks/BBCA/quote","params":{"fields":"last"}},{"id":"b","path":"/stocks/ZZZZ/quote"}],"max_credits":5}` {
		t.Fatalf("body %s", body)
	}
	d := res.Data
	if d.Status != BatchPartial || len(d.Results) != 2 || *res.Billing.CreditsCharged != 1 || res.RequestID != "req_b" {
		t.Fatalf("data=%+v billing=%+v", d, res.Billing)
	}
	var q StocksSymbolQuoteData
	if err := d.Results[0].Decode(&q); err != nil || q.Last != 9850 || d.Results[0].Meta.Symbol != "BBCA" || d.Results[0].CreditsCharged != 1 {
		t.Fatalf("item a: %v %+v", err, q)
	}
	if err := d.Results[1].Decode(&q); !errors.Is(err, ErrSymbolNotFound) {
		t.Fatalf("item b: %v", err)
	}
}

func TestQuotaEstimate(t *testing.T) {
	var body, path string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body, path = string(b), r.Method+" "+r.URL.Path
		writeOK(w, map[string]any{"free": false, "pricing_version": "2026-11-27", "total_max": 35,
			"items": []map[string]any{{"id": "a", "path": "/stocks/BBCA/trades", "credits_max": 34}, {"id": "b", "path": "/stocks/BBCA/quote", "credits_max": 1}}}, nil)
	})
	res, err := c.Quota.Estimate(context.Background(), QuotaEstimateRequest{Items: []BatchItem{{ID: "a", Path: "/stocks/BBCA/trades", Params: map[string]string{"date": "2026-11-27"}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if path != "POST /quota/estimate" || body != `{"items":[{"id":"a","path":"/stocks/BBCA/trades","params":{"date":"2026-11-27"}}]}` {
		t.Fatalf("%s %s", path, body)
	}
	if res.Data.TotalMax != 35 || len(res.Data.Items) != 2 || res.Data.Items[0].CreditsMax != 34 || res.Data.PricingVersion != "2026-11-27" {
		t.Fatalf("%+v", res.Data)
	}
}
