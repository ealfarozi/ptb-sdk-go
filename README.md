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
| `POST /batch` | `c.Batch(ctx, body, nil)` |

Peta 69 operasi ada di `ptb.Operations`. Parameter angka opsional memakai pointer, misalnya `Limit: ptb.Int(500)`. Endpoint yang belum ada di SDK bisa dipanggil dengan `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)`.

### Paging

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // mengikuti meta.next_cursor, 1.000 baris (1 Kredit) per halaman
}
```

Biaya 1 Kredit per halaman berlaku kecuali untuk data trade sesi hari ini (`trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary`, `pressure`): ditagih 5 Kredit per 1.000 trade yang belum dibayar (minimal 5 per request), dan trade yang sudah dibayar dipakai bersama per akun + saham + hari.

### Kredit, ETag, dan 304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304, 0 Kredit */ }
```

`r.RateLimit` berisi `Limit`, `Remaining`, dan `Reset`.

### Retry dan idempotency

Status 429, 5xx (termasuk 503 `preparing` saat data sedang disiapkan), dan error jaringan diulang otomatis (`WithMaxRetries(3)`) dengan backoff eksponensial + jitter. `Retry-After` diikuti persis. Setiap `POST` membawa `Idempotency-Key` otomatis yang sama di setiap retry. Kunci sendiri bisa diberikan lewat `ptb.IdempotencyKey("...")`.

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
s.Subscribe(ctx, "trades", []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, "trades", []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // data awal: hanya 1.000 trade terakhir
s.Subscribe(ctx, "orderflow", []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) {
    if err != nil { log.Fatal(err) }
    if m.Type == "event" { fmt.Println(m.Symbol, *m.Seq, string(m.Data)) }
}
```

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

- **Every `/v1` endpoint** as a typed method on a service (`c.Stocks`, `c.Market`, `c.Indices`, ...), with generated `...Params` and response structs. `ptb.Operations` maps all 69 operations.
- **Paging:** `...Iter` methods return `iter.Seq2[T, error]` that follow `meta.next_cursor` (1,000 rows and 1 Kredit per page). Exception: today's trade data (`trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary`, `pressure`) is billed 5 Kredit per 1,000 not-yet-paid trades (minimum 5 per request), shared per account + symbol + day.
- **Credits:** `Response.Billing` exposes the `billing` block and the `X-PTB-Credits-*` headers. `Response.RateLimit` is also available.
- **ETag:** `ptb.IfNoneMatch(etag)`. A 304 sets `NotModified` and costs 0 Kredit.
- **Retries:** 429, 5xx (including 503 `preparing` while data is being prepared), and network errors use exponential backoff with jitter. `Retry-After` is honoured.
- **Idempotency:** automatic `Idempotency-Key` on every `POST`, stable across retries.
- **Typed errors:** `*APIError` plus sentinels for every catalog code, matched with `errors.Is`.
- **WebSocket:** `Stream` supports subscribe/unsubscribe/resume, auto-reconnect, and idle ping. Only `trades` is resumed from the last `seq` per symbol (resent trades cost 5 Kredit per 1,000); other channels are simply re-subscribed. Per-channel rates are listed in `spec/asyncapi.json` (e.g. `picks` costs 1 Kredit per minute; `bookevents` 5 Kredit per second per symbol, with no initial data and no resume).

See [`examples/`](examples).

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
