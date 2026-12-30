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
		writeOK(w, map[string]any{"close": 9850}, nil)
	}))
	defer srv.Close()
	c, _ := New(WithBaseURL(srv.URL))
	r, err := c.Stocks.Performance(context.Background(), "BBCA", &StocksSymbolPerformanceParams{Periods: "1d"})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer ptbk_test_env" || uri != "/stocks/BBCA/performance?periods=1d" {
		t.Fatalf("auth=%q uri=%q", auth, uri)
	}
	if r.Data.Close != 9850 || *r.Billing.CreditsCharged != 1 || *r.Billing.HeaderRemaining != 99 || r.ETag != `"abc"` || *r.RateLimit.Remaining != 149 || r.RequestID != "req_1" {
		t.Fatalf("bad response %+v", r)
	}
}

func TestNetFlowRangeSendsFromAndTo(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.RawQuery; q != "from=2026-12-01&to=2026-12-29" {
			t.Errorf("query %q", q)
		}
		writeOK(w, map[string]any{"sessions": 19, "missing_sessions": []string{"2026-12-28"}, "rows": []any{}}, nil)
	})
	r, err := c.Market.NetFlow(context.Background(), &MarketNetFlowParams{From: "2026-12-01", To: "2026-12-29"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Data.Sessions != 19 || len(r.Data.MissingSessions) != 1 {
		t.Fatalf("got %+v", r.Data)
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
		{400, CodeInvalidParamLegacy, ErrInvalidParams},
		{403, CodeAccessBlocked, ErrAccessBlocked},
		{409, CodeIdempotencyInProgress, ErrIdempotencyInProgress},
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

func TestLiveWindowBeforeSeq(t *testing.T) {
	var got string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query().Get("before_seq")
		writeOK(w, []map[string]any{}, map[string]any{"live_window": map[string]any{
			"from_seq": 4001, "to_seq": 5000, "trades": 1000, "session_trades": 5000, "has_older": true, "next_before_seq": 4001,
		}})
	})
	seq := int64(5001)
	res, err := c.Stocks.Trades(context.Background(), "BBCA", &StocksSymbolTradesParams{BeforeSeq: &seq})
	if err != nil {
		t.Fatal(err)
	}
	lw := res.Meta.LiveWindow
	if got != "5001" || lw == nil || !lw.HasOlder || lw.Trades != 1000 || lw.NextBeforeSeq == nil || *lw.NextBeforeSeq != 4001 {
		t.Fatalf("before_seq=%q live_window=%+v", got, lw)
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
	if len(Operations) != 86 {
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

func TestCompare(t *testing.T) {
	var uri string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		uri = r.URL.RequestURI()
		writeOK(w, map[string]any{
			"series":  []map[string]any{{"date": "2026-12-01", "values": map[string]any{"BBCA": 1.25, "BBRI": -0.5}}},
			"symbols": []map[string]any{{"code": "BBCA", "last": 9850}},
		}, nil)
	})
	res, err := c.Compare(context.Background(), &CompareParams{Symbols: "BBCA,BBRI"})
	if err != nil {
		t.Fatal(err)
	}
	if uri != "/compare?symbols=BBCA%2CBBRI" || res.Data.Series[0].Values["BBCA"] != 1.25 || res.Data.Symbols[0].Code != "BBCA" {
		t.Fatalf("uri=%s data=%+v", uri, res.Data)
	}
}

func TestDoWithBody(t *testing.T) {
	var method, ct, body string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, ct, body = r.Method, r.Header.Get("Content-Type"), string(b)
		writeOK(w, map[string]any{"ok": true}, nil)
	})
	res, err := Do[map[string]bool](c, context.Background(), http.MethodPost, "/future", nil, map[string]int{"n": 1})
	if err != nil || !res.Data["ok"] {
		t.Fatalf("%v %+v", err, res)
	}
	if method != "POST" || ct != "application/json" || body != `{"n":1}` {
		t.Fatalf("%s %s %s", method, ct, body)
	}
}

func TestHeaderAndUserAgentOptions(t *testing.T) {
	var ua, x string
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		ua, x = r.Header.Get("User-Agent"), r.Header.Get("X-Trace")
		writeOK(w, map[string]any{}, nil)
	}, WithHeader("X-Trace", "t1"), WithUserAgent("myapp/1"))
	if _, err := c.Account.Get(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if ua != "myapp/1" || x != "t1" {
		t.Fatalf("ua=%q x=%q", ua, x)
	}
	d, _ := New(WithAPIKey("k"))
	if d.userAgent != "ptb-sdk-go/"+Version || d.timeout != 30*time.Second {
		t.Fatalf("defaults ua=%q timeout=%v", d.userAgent, d.timeout)
	}
}

func TestWithBackoff(t *testing.T) {
	c, _ := New(WithAPIKey("k"), WithBackoff(100*time.Millisecond, 300*time.Millisecond))
	for attempt, hi := range []time.Duration{100, 200, 300, 300} {
		hi *= time.Millisecond
		d := c.backoff(attempt, "")
		if d < hi/2 || d > hi {
			t.Fatalf("attempt %d: %v not in [%v, %v]", attempt, d, hi/2, hi)
		}
	}
	if d := c.backoff(0, "7"); d != 7*time.Second {
		t.Fatalf("Retry-After must win: %v", d)
	}
}

func TestWithTimeoutPerAttempt(t *testing.T) {
	var mu sync.Mutex
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		first := n == 1
		mu.Unlock()
		if first {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		writeOK(w, map[string]any{}, nil)
	}, WithTimeout(50*time.Millisecond))
	start := time.Now()
	if _, err := c.Account.Get(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if n != 2 || time.Since(start) > time.Second {
		t.Fatalf("n=%d took %v", n, time.Since(start))
	}
	c2 := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}, WithTimeout(20*time.Millisecond), WithMaxRetries(1))
	var ce *ConnectionError
	if _, err := c2.Account.Get(context.Background(), nil); !errors.As(err, &ce) {
		t.Fatalf("got %v", err)
	}
}

func TestContextCancelMidRetry(t *testing.T) {
	n := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) { n++; writeErr(w, 503, "x") })
	ctx, cancel := context.WithCancel(context.Background())
	c.sleep = func(ctx context.Context, d time.Duration) error { cancel(); return sleepCtx(ctx, time.Hour) }
	_, err := c.Account.Get(ctx, nil)
	if !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestServerErrorIsNotPreparing(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) { writeErr(w, 503, "unavailable") }, WithMaxRetries(0))
	_, err := c.Account.Get(context.Background(), nil)
	if !errors.Is(err, ErrServer) || errors.Is(err, ErrDataPreparing) {
		t.Fatalf("err=%v", err)
	}
	c = newTest(t, func(w http.ResponseWriter, r *http.Request) { writeErr(w, 202, "") }, WithMaxRetries(0))
	_, err = c.Account.Get(context.Background(), nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 202 || errors.Is(err, ErrDataPreparing) {
		t.Fatalf("202 err=%v", err)
	}
}

func TestChannelsCopy(t *testing.T) {
	a := Channels()
	a[0] = "mutated"
	if b := Channels(); b[0] != ChannelTrades || len(b) != 10 {
		t.Fatal(b)
	}
}

func TestParamMapAcceptsNumbers(t *testing.T) {
	var it BatchItem
	if err := json.Unmarshal([]byte(`{"id":"a","path":"/x","params":{"limit":1000,"adj":true,"date":"2026-11-27"}}`), &it); err != nil {
		t.Fatal(err)
	}
	if it.Params["limit"] != "1000" || it.Params["adj"] != "true" || it.Params["date"] != "2026-11-27" {
		t.Fatalf("%v", it.Params)
	}
	_ = BatchItem{Params: map[string]string{"from": "2026-11-01"}} // map literals still compile
	if err := json.Unmarshal([]byte(`{"params":{"x":[1]}}`), &it); err == nil {
		t.Fatal("array accepted")
	}
}
