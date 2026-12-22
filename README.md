**Bahasa / Language:** [Indonesia](README.md) · [English](README.en.md) · [繁體中文（香港）](README.zh-hk.md) · [简体中文](README.zh-cn.md) · [한국어](README.ko.md) · [日本語](README.ja.md)

# PTB SDK for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/ealfarozi/ptb-sdk-go.svg)](https://pkg.go.dev/github.com/ealfarozi/ptb-sdk-go) [![Release](https://img.shields.io/github/v/tag/ealfarozi/ptb-sdk-go?label=version&sort=semver)](https://github.com/ealfarozi/ptb-sdk-go/releases) [![CI](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

SDK resmi **PTB Public API**: data & analitik saham Bursa Efek Indonesia (REST + WebSocket).
Official Go SDK for the **PTB Public API**: Indonesia Stock Exchange data & analytics (REST + WebSocket).

[Bahasa Indonesia](#bahasa-indonesia) · [English](#english) · Docs: https://developers.papertobillion.com

---

## Bahasa Indonesia

### Instalasi

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

Membutuhkan Go 1.23+ (iterator `range`-over-func). Satu-satunya dependensi adalah `github.com/coder/websocket`. Pakai rilis Go terbaru: perbaikan keamanan library standar (mis. `net/http`, `crypto/x509`) datang dari toolchain Anda, bukan dari modul ini.

### Mulai cepat

```bash
export PTB_API_KEY=ptbk_live_...
```

```go
import ptb "github.com/ealfarozi/ptb-sdk-go"

c, err := ptb.New() // membaca PTB_API_KEY; atau ptb.New(ptb.WithAPIKey(k))
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
fmt.Println(q.Data.Last)
fmt.Println(*q.Billing.CreditsCharged, *q.Billing.BalanceAfter) // blok billing
fmt.Println(*q.Billing.HeaderCharged, *q.Billing.HeaderRemaining) // header X-PTB-Credits-*
```

### Semua endpoint

| Path | Method |
|---|---|
| `GET /stocks/{symbol}/trades` | `c.Stocks.Trades(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"})` |
| `GET /stocks/{symbol}/brokers/summary` | `c.Stocks.BrokersSummary(ctx, "BBCA", nil)` |
| `GET /market/net-flow` | `c.Market.NetFlow(ctx, nil)` |
| `GET /indices/{code}` | `c.Indices.Get(ctx, "IHSG", &ptb.IndicesCodeParams{Interval: "1d"})` |
| `GET /compare` | `c.Compare(ctx, &ptb.CompareParams{Symbols: "BBCA,BBRI"})` |
| `POST /batch` | `c.Batch(ctx, ptb.BatchRequest{...}, nil)` |

Peta 86 operasi ada di `ptb.Operations`. Parameter angka opsional memakai pointer, misalnya `Limit: ptb.Int(500)`. Endpoint yang belum ada di SDK bisa dipanggil dengan `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)`.

### Fitur member

Method `c.Me.*` membaca dan mengubah data milik akun pemilik API key (Watchlist, Alert Autopilot, notifikasi, kuis chart, Jurnal), dengan aturan akses yang sama seperti web dan MCP. Akun yang Prime-nya berakhir dan tidak punya token ditolak 403 sampai diperpanjang; Jurnal dan kuis hanya untuk Prime aktif dan staf. Biaya 1 Kredit per hit; permintaan yang ditolak tidak dipotong. Setiap notifikasi Alert Autopilot memotong 2 token Play, jadi `"acceptCost": true` wajib saat membuat atau mengaktifkan lagi.

```go
c.Me.UpdateWatchlist(ctx, map[string]any{"action": "add", "symbols": []string{"BBCA", "TLKM"}}, nil)
c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"})
c.Me.CreateAlert(ctx, map[string]any{"kind": "price", "symbol": "BBCA", "condition": "crossing_down",
	"price": 7000, "expiresDays": 7, "acceptCost": true}, nil)
c.Me.Journal(ctx, "theses", nil)                                              // daftar tesis
c.Me.UpdateJournal(ctx, "theses/<id>", map[string]any{"reason": "..."}, nil) // "/" boleh, ".." ditolak
c.Guide.Get(ctx, nil)                                                         // panduan fitur, 0 Kredit
```

Path jurnal boleh berisi `/` (mis. `theses/<id>`, `daily/2026-12-16`) dan dikirim tanpa di-escape. Segmen kosong, `.`, `..`, atau karakter selain huruf, angka, `_`, `-`, `.` ditolak dengan `error` sebelum request dikirim. Endpoint baru lain: `Screener.Brokers`, `Reference.ExtremeResults`.

### Paging

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // mengikuti meta.next_cursor, 1.000 baris (1 Kredit) per halaman
}
```

Biaya 1 Kredit per halaman berlaku kecuali untuk data trade sesi hari ini (`trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary`, `pressure`): 5 Kredit per hit. Satu hit memakai maksimal 1.000 trade (default 1.000 trade terakhir, atau yang terakhir di dalam `from_time`/`to_time`). Trade lebih lama diambil dengan `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq`, 5 Kredit per halaman. Hit ulang tetap ditagih penuh walau trade-nya sama. Halaman ini tidak lewat `next_cursor`, jadi `*Iter`/`*_iter` tidak mengikutinya.

Tarif lain: trade, Order Flow, dan Big Trade sesi yang sudah selesai 4 Kredit per halaman; `/market/eod` 10 Kredit per halaman; `/stocks/{symbol}/brokers/summary` 3 Kredit per hit. Respons 304 ditagih seperti respons penuh. WebSocket: `trades`/`orderflow`/`bigtrades`/`bookevents` 5 Kredit per detik, `orderbook` 1 Kredit per detik, `quote`/`index`/`picks` 1 Kredit per menit, `heatmap`/`market` 5 Kredit per menit; selama berlangganan, setiap menit penuh tanpa data tetap ditagih minimal 1 Kredit per channel per saham, dan koneksi tanpa langganan ditutup setelah 15 menit (`idle_timeout`). Daftar tarif lengkap dan paket Kredit: https://developers.papertobillion.com/docs/pricing

`ptb.LiveWindows` menelusuri sesi hari ini mundur per jendela 1.000 trade dengan mengisi `before_seq` otomatis. **Setiap halaman 5 Kredit**, jadi batas `maxPages` wajib diisi (di bawah 1 dianggap 1). Berhenti saat `has_older` false, `next_before_seq` null, batas tercapai, atau respons tanpa `live_window` (sesi selesai: satu respons saja).

```go
for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", nil, 3) {
    if err != nil { return err }
    lw := res.Meta.LiveWindow // nil = sesi selesai
    _ = lw
}
```

### Kredit, ETag, dan 304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304, ditagih seperti respons penuh */ }
```

`r.RateLimit` berisi `Limit`, `Remaining`, dan `Reset`.

### Retry dan idempotency

Status 202, 429, 5xx (termasuk 503 `preparing` saat data sedang disiapkan; setelah retry habis cocok dengan `ErrDataPreparing`, bukan `ErrServer`), dan error jaringan diulang otomatis (`WithMaxRetries(3)`) dengan backoff eksponensial + jitter (`WithBackoff`). `Retry-After` diikuti persis. Setiap percobaan punya batas waktu sendiri, `WithTimeout(30*time.Second)` secara default (0 = tanpa batas); `ctx` membatasi seluruh panggilan. Setiap request (GET, POST, PUT, PATCH, DELETE) membawa `Idempotency-Key` otomatis yang sama di setiap retry. Kunci sendiri bisa diberikan lewat `ptb.IdempotencyKey("...")`.

### Batch dan perkiraan biaya

```go
est, _ := c.Quota.Estimate(ctx, ptb.QuotaEstimateRequest{Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
}}, nil)
fmt.Println(est.Data.TotalMax) // 0 Kredit

res, err := c.Batch(ctx, ptb.BatchRequest{MaxCredits: 50, Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
    {ID: "o", Path: "/stocks/BBRI/ohlcv", Params: map[string]string{"from": "2026-11-01", "to": "2026-11-26"}},
}}, nil)
for _, it := range res.Data.Results { // res.Data.Status: COMPLETE, PARTIAL, FAILED
    var q ptb.StocksSymbolQuoteData
    if it.ID == "q" && it.Decode(&q) == nil { fmt.Println(q.Last) } // item gagal: it.Err() / errors.Is
}
```

### Tanggal

Tanggal dan waktu selalu berupa string (permanen, juga di v1): tanggal `YYYY-MM-DD` hari bursa WIB, timestamp ISO 8601 dengan offset `+07:00`.

### Error

```go
_, err := c.Stocks.Quote(ctx, "XXXX", nil)
if errors.Is(err, ptb.ErrSymbolNotFound) { ... }
var ae *ptb.APIError
if errors.As(err, &ae) { fmt.Println(ae.Status, ae.Code, ae.RequestID, ae.DocsURL, ae.RetryAfter) }
```

Sentinel yang tersedia: `ErrInvalidParams`, `ErrRangeTooLarge`, `ErrUnauthorized`, `ErrInsufficientCredits`, `ErrNotFound`, `ErrSymbolNotFound`, `ErrRateLimited`, `ErrDataPreparing`, dan `ErrServer`. Error jaringan berbentuk `*ptb.ConnectionError`.

### WebSocket

```go
s, _ := ptb.NewStream()
defer s.Close()
s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, ptb.ChannelTrades, []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // data awal: hanya 1.000 trade terakhir
s.Subscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) { // iter.Seq2[StreamMessage, error]
    if err != nil { log.Fatal(err) } // mis. ptb.ErrMaxReconnects
    switch m.Type {
    case "event": fmt.Println(m.Symbol, *m.Seq, string(m.Data))
    case "error": fmt.Println(m.Error.Code, m.Error.Message) // *ptb.StreamError, stream tetap jalan
    }
}
s.Unsubscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"}) // opsi sama dengan Subscribe
```

Opsi: `ptb.NewStream(ptb.WithStreamURL(u), ptb.WithStreamAPIKey(k), ptb.WithStreamPingInterval(d), ptb.WithStreamBackoff(min, max), ptb.WithStreamMaxReconnects(n))`. Daftar channel: konstanta `ptb.Channel*` atau `ptb.Channels()`.

Kalau koneksi putus, SDK menyambung ulang dengan backoff lalu `subscribe` lagi ke semua channel. Hanya channel `trades` yang di-`resume` dari `seq` terakhir per saham (trade yang dikirim ulang ditagih 5 Kredit per 1.000); channel lain cukup di-subscribe ulang dan melanjutkan dari data live. Tarif channel tercantum di `spec/asyncapi.json`; misalnya `picks` 1 Kredit per menit (satu langganan, tanpa `symbols`) dan `bookevents` 5 Kredit per detik per saham tanpa data awal dan tanpa resume. `ping` dikirim saat koneksi diam.

Contoh lengkap ada di [`examples/`](examples).

---

## English

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

Go 1.23+; use a current Go release, since standard-library security fixes come from your toolchain.

```go
c, err := ptb.New() // reads PTB_API_KEY
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
```

- **Every `/v1` endpoint** as a typed method on a service (`c.Stocks`, `c.Market`, `c.Indices`, ...), with generated `...Params` and response structs. `ptb.Operations` maps all 86 operations.
- **Paging:** `...Iter` methods return `iter.Seq2[T, error]` that follow `meta.next_cursor` (1,000 rows and 1 Kredit per page). Exception: today's trade data (`trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary`, `pressure`) costs 5 Kredit per hit and uses at most 1,000 trades; older trades page backwards with `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq` (5 Kredit per page, not followed by the iterators; use `ptb.LiveWindows(c, ctx, path, query, maxPages)` to walk them with an explicit page cap). Repeat hits are charged in full. Other rates: finished-session trades/Order Flow/Big Trade 4 Kredit per page, `/market/eod` 10 per page, broker summary 3 per hit; WebSocket channels bill per second or per minute, every full minute without data while subscribed costs at least 1 Kredit per channel per symbol, and idle connections close after 15 minutes (`idle_timeout`). See https://developers.papertobillion.com/docs/pricing.
- **Credits:** `Response.Billing` exposes the `billing` block and the `X-PTB-Credits-*` headers. `Response.RateLimit` is also available.
- **ETag:** `ptb.IfNoneMatch(etag)`. A 304 sets `NotModified` and is billed like a full response.
- **Retries and timeouts:** 202, 429, 5xx (including 503 `preparing` while data is being prepared, which matches `ErrDataPreparing` rather than `ErrServer`), and network errors use exponential backoff with jitter. `Retry-After` is honoured. `WithTimeout` (default 30s) bounds each attempt.
- **Batch:** `c.Batch(ctx, ptb.BatchRequest{...})` returns a typed `BatchResult`; `BatchItemResult.Decode(&v)` decodes an item, `Err()` returns its `*APIError`. `c.Quota.Estimate` takes a `QuotaEstimateRequest`.
- **Dates:** dates and timestamps are strings, permanently (`YYYY-MM-DD` in WIB, ISO 8601 with `+07:00`).
- **Idempotency:** automatic `Idempotency-Key` on every request (GET, POST, PUT, PATCH, DELETE), stable across retries.
- **Typed errors:** `*APIError` plus sentinels for every catalog code, matched with `errors.Is`.
- **WebSocket:** `Stream` (options `WithStream*`, channels `ptb.Channel*` / `ptb.Channels()`, `Messages` returns `iter.Seq2`, errors as `*StreamError`) supports subscribe/unsubscribe/resume, auto-reconnect, and idle ping. Only `trades` is resumed from the last `seq` per symbol (resent trades cost 5 Kredit per 1,000); other channels are simply re-subscribed. Per-channel rates are listed in `spec/asyncapi.json` (e.g. `picks` costs 1 Kredit per minute; `bookevents` 5 Kredit per second per symbol, with no initial data and no resume).

See [`examples/`](examples).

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
