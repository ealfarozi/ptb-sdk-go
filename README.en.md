**Bahasa / Language:** [Indonesia](README.md) · [English](README.en.md) · [繁體中文（香港）](README.zh-hk.md) · [简体中文](README.zh-cn.md) · [한국어](README.ko.md) · [日本語](README.ja.md)

# PTB SDK for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/ealfarozi/ptb-sdk-go.svg)](https://pkg.go.dev/github.com/ealfarozi/ptb-sdk-go) [![Release](https://img.shields.io/github/v/tag/ealfarozi/ptb-sdk-go?label=version&sort=semver)](https://github.com/ealfarozi/ptb-sdk-go/releases) [![CI](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

Official Go SDK for the **PTB Public API**: Indonesia Stock Exchange data & analytics (REST + WebSocket).

Docs: https://developers.papertobillion.com

---

### Install

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

Requires Go 1.23+ (`range`-over-func iterators). The only dependency is `github.com/coder/websocket`. Use a current Go release: standard-library security fixes (e.g. `net/http`, `crypto/x509`) come from your toolchain, not from this module.

### Quickstart

```bash
export PTB_API_KEY=ptbk_live_...
```

```go
import ptb "github.com/ealfarozi/ptb-sdk-go"

c, err := ptb.New() // reads PTB_API_KEY; or ptb.New(ptb.WithAPIKey(k))
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
fmt.Println(q.Data.Last)
fmt.Println(*q.Billing.CreditsCharged, *q.Billing.BalanceAfter) // billing block
fmt.Println(*q.Billing.HeaderCharged, *q.Billing.HeaderRemaining) // X-PTB-Credits-* headers
```

### All endpoints

| Path | Method |
|---|---|
| `GET /stocks/{symbol}/trades` | `c.Stocks.Trades(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"})` |
| `GET /stocks/{symbol}/brokers/summary` | `c.Stocks.BrokersSummary(ctx, "BBCA", nil)` |
| `GET /market/net-flow` | `c.Market.NetFlow(ctx, nil)` |
| `GET /indices/{code}` | `c.Indices.Get(ctx, "IHSG", &ptb.IndicesCodeParams{Interval: "1d"})` |
| `GET /compare` | `c.Compare(ctx, &ptb.CompareParams{Symbols: "BBCA,BBRI"})` |
| `POST /batch` | `c.Batch(ctx, ptb.BatchRequest{...}, nil)` |

A map of the 86 operations is in `ptb.Operations`. Optional numeric parameters use pointers, for example `Limit: ptb.Int(500)`. Endpoints not yet in the SDK can be called with `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)`.

### Member features

`c.Me.*` methods read and change the data of the account that owns the API key (Watchlist, Alert Autopilot, notifications, chart quiz, Journal), with the same access rules as the web app and MCP. An account whose Prime ended and that has no tokens gets 403 until renewed; Journal and quiz are for active Prime and staff only. 1 Kredit per hit; refused requests are not charged. Every Alert Autopilot notification costs 2 Play tokens, so `"acceptCost": true` is required to create or resume one.

```go
c.Me.UpdateWatchlist(ctx, map[string]any{"action": "add", "symbols": []string{"BBCA", "TLKM"}}, nil)
c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"})
c.Me.CreateAlert(ctx, map[string]any{"kind": "price", "symbol": "BBCA", "condition": "crossing_down",
	"price": 7000, "expiresDays": 7, "acceptCost": true}, nil)
c.Me.Journal(ctx, "theses", nil)                                              // list theses
c.Me.UpdateJournal(ctx, "theses/<id>", map[string]any{"reason": "..."}, nil) // "/" allowed, ".." rejected
c.Guide.Get(ctx, nil)                                                         // feature guide, 0 Kredit
```

A journal path may contain `/` (e.g. `theses/<id>`, `daily/2026-12-16`) and is sent unescaped. Empty, `.` and `..` segments, or characters other than letters, digits, `_`, `-`, `.`, are rejected with an `error` before any request. Other new endpoints: `Screener.Brokers`, `Reference.ExtremeResults`.

### Paging

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // follows meta.next_cursor, 1,000 rows (1 credit) per page
}
```

The cost of 1 credit per page applies except for today's session trade data (`trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary`, `pressure`): 5 credits per hit. One hit uses at most 1,000 trades (default the latest 1,000, or the latest inside `from_time`/`to_time`). Fetch older trades with `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq`, 5 credits per page. Repeat hits are charged in full even for the same trades. These pages do not use `next_cursor`, so the iterators do not follow them.

Other rates: trades, Order Flow, and Big Trade of a finished session cost 4 credits per page; `/market/eod` 10 credits per page; `/stocks/{symbol}/brokers/summary` 3 credits per hit. A 304 response is billed like a full response. WebSocket: `trades`/`orderflow`/`bigtrades`/`bookevents` 5 credits per second, `orderbook` 1 credit per second, `quote`/`index`/`picks` 1 credit per minute, `heatmap`/`market` 5 credits per minute; while subscribed, every full minute without data still costs at least 1 credit per channel per symbol, and a connection with no subscriptions is closed after 15 minutes (`idle_timeout`). Full rate list and credit plans: https://developers.papertobillion.com/docs/pricing

`ptb.LiveWindows` walks today's session backwards one 1,000-trade window at a time and fills `before_seq` for you. **Each page costs 5 Kredit**, so `maxPages` is required (below 1 means 1). It stops when `has_older` is false, `next_before_seq` is null, the cap is reached, or the response has no `live_window` (finished session: one response only).

```go
for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", nil, 3) {
    if err != nil { return err }
    lw := res.Meta.LiveWindow // nil = finished session
    _ = lw
}
```

### Credits, ETag, and 304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304, billed like a full response */ }
```

`r.RateLimit` contains `Limit`, `Remaining`, and `Reset`.

### Retry and idempotency

Status 202, 429, 5xx (including 503 `preparing` while data is being prepared; once retries are exhausted it matches `ErrDataPreparing`, not `ErrServer`), and network errors are retried automatically (`WithMaxRetries(3)`) with exponential backoff + jitter (`WithBackoff`). `Retry-After` is followed exactly. Each attempt has its own time limit, `WithTimeout(30*time.Second)` by default (0 = no limit); `ctx` bounds the whole call. Every request (GET, POST, PUT, PATCH, DELETE) carries an automatic `Idempotency-Key` that stays the same on every retry. You can pass your own key via `ptb.IdempotencyKey("...")`.

### Batch and cost estimates

```go
est, _ := c.Quota.Estimate(ctx, ptb.QuotaEstimateRequest{Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
}}, nil)
fmt.Println(est.Data.TotalMax) // 0 credits

res, err := c.Batch(ctx, ptb.BatchRequest{MaxCredits: 50, Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
    {ID: "o", Path: "/stocks/BBRI/ohlcv", Params: map[string]string{"from": "2026-11-01", "to": "2026-11-26"}},
}}, nil)
for _, it := range res.Data.Results { // res.Data.Status: COMPLETE, PARTIAL, FAILED
    var q ptb.StocksSymbolQuoteData
    if it.ID == "q" && it.Decode(&q) == nil { fmt.Println(q.Last) } // failed item: it.Err() / errors.Is
}
```

### Dates

Dates and times are always strings (permanently, including in v1): dates are `YYYY-MM-DD` WIB trading days, timestamps are ISO 8601 with a `+07:00` offset.

### Errors

```go
_, err := c.Stocks.Quote(ctx, "XXXX", nil)
if errors.Is(err, ptb.ErrSymbolNotFound) { ... }
var ae *ptb.APIError
if errors.As(err, &ae) { fmt.Println(ae.Status, ae.Code, ae.RequestID, ae.DocsURL, ae.RetryAfter) }
```

Available sentinels: `ErrInvalidParams`, `ErrRangeTooLarge`, `ErrUnauthorized`, `ErrInsufficientCredits`, `ErrNotFound`, `ErrSymbolNotFound`, `ErrRateLimited`, `ErrDataPreparing`, and `ErrServer`. Network errors are `*ptb.ConnectionError`.

### WebSocket

```go
s, _ := ptb.NewStream()
defer s.Close()
s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, ptb.ChannelTrades, []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // initial data: only the last 1,000 trades
s.Subscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) { // iter.Seq2[StreamMessage, error]
    if err != nil { log.Fatal(err) } // e.g. ptb.ErrMaxReconnects
    switch m.Type {
    case "event": fmt.Println(m.Symbol, *m.Seq, string(m.Data))
    case "error": fmt.Println(m.Error.Code, m.Error.Message) // *ptb.StreamError, the stream keeps running
    }
}
s.Unsubscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"}) // same options as Subscribe
```

Options: `ptb.NewStream(ptb.WithStreamURL(u), ptb.WithStreamAPIKey(k), ptb.WithStreamPingInterval(d), ptb.WithStreamBackoff(min, max), ptb.WithStreamMaxReconnects(n))`. Channel list: the `ptb.Channel*` constants or `ptb.Channels()`.

If the connection drops, the SDK reconnects with backoff and then `subscribe`s again to every channel. Only the `trades` channel is `resume`d from the last `seq` per symbol (resent trades cost 5 credits per 1,000); other channels are simply re-subscribed and continue from live data. Channel rates are listed in `spec/asyncapi.json`; for example `picks` costs 1 credit per minute (one subscription, no `symbols`) and `bookevents` 5 credits per second per symbol, with no initial data and no resume. `ping` is sent while the connection is idle.

Full examples are in [`examples/`](examples).

---

## Development

```bash
npx @stoplight/prism-cli@5.14.2 mock -p 4010 spec/openapi.json &   # mock server from the contract
PTB_MOCK_URL=http://127.0.0.1:4010 go test -race ./...
go vet ./...
python3 scripts/generate.py --lang go --out endpoints_gen.go && gofmt -w endpoints_gen.go   # after spec/ changes
```

`endpoints_gen.go` is generated from `spec/openapi.json`. CI fails if it is out of date.

This SDK is a thin client only. It contains no PTB analytics logic. Market data is information, not investment advice.

## License

MIT
