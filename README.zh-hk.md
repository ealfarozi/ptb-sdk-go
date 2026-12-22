**Bahasa / Language:** [Indonesia](README.md) · [English](README.en.md) · [繁體中文（香港）](README.zh-hk.md) · [简体中文](README.zh-cn.md) · [한국어](README.ko.md) · [日本語](README.ja.md)

# PTB SDK for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/ealfarozi/ptb-sdk-go.svg)](https://pkg.go.dev/github.com/ealfarozi/ptb-sdk-go) [![Release](https://img.shields.io/github/v/tag/ealfarozi/ptb-sdk-go?label=version&sort=semver)](https://github.com/ealfarozi/ptb-sdk-go/releases) [![CI](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**PTB Public API** 官方 Go SDK：印尼證券交易所股票數據及分析（REST + WebSocket）。

文件：https://developers.papertobillion.com

---

### 安裝

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

需要 Go 1.23+（`range`-over-func 迭代器）。唯一的依賴是 `github.com/coder/websocket`。請使用最新的 Go 版本：標準函式庫的安全修補（例如 `net/http`、`crypto/x509`）來自你的 toolchain，而非此模組。

### 快速開始

```bash
export PTB_API_KEY=ptbk_live_...
```

```go
import ptb "github.com/ealfarozi/ptb-sdk-go"

c, err := ptb.New() // 讀取 PTB_API_KEY；或 ptb.New(ptb.WithAPIKey(k))
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
fmt.Println(q.Data.Last)
fmt.Println(*q.Billing.CreditsCharged, *q.Billing.BalanceAfter) // billing 區塊
fmt.Println(*q.Billing.HeaderCharged, *q.Billing.HeaderRemaining) // X-PTB-Credits-* header
```

### 所有端點

| Path | Method |
|---|---|
| `GET /stocks/{symbol}/trades` | `c.Stocks.Trades(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"})` |
| `GET /stocks/{symbol}/brokers/summary` | `c.Stocks.BrokersSummary(ctx, "BBCA", nil)` |
| `GET /market/net-flow` | `c.Market.NetFlow(ctx, nil)` |
| `GET /indices/{code}` | `c.Indices.Get(ctx, "IHSG", &ptb.IndicesCodeParams{Interval: "1d"})` |
| `GET /compare` | `c.Compare(ctx, &ptb.CompareParams{Symbols: "BBCA,BBRI"})` |
| `POST /batch` | `c.Batch(ctx, ptb.BatchRequest{...}, nil)` |

86 個操作的對照表在 `ptb.Operations`。可選的數值參數使用指標，例如 `Limit: ptb.Int(500)`。SDK 尚未收錄的端點可用 `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)` 呼叫。

### 會員功能

`c.Me.*` 方法讀取及修改 API 密鑰所屬帳戶的資料（Watchlist、Alert Autopilot、通知、圖表測驗、Journal），存取規則與網頁版及 MCP 相同。Prime 已到期且沒有代幣的帳戶在續期前會收到 403；Journal 及測驗只限有效 Prime 會員及員工。每次呼叫 1 Kredit，被拒絕的請求不扣費。每則 Alert Autopilot 通知扣 2 個 Play 代幣，因此建立或恢復時必須傳 `"acceptCost": true`。

```go
c.Me.UpdateWatchlist(ctx, map[string]any{"action": "add", "symbols": []string{"BBCA", "TLKM"}}, nil)
c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"})
c.Me.CreateAlert(ctx, map[string]any{"kind": "price", "symbol": "BBCA", "condition": "crossing_down",
	"price": 7000, "expiresDays": 7, "acceptCost": true}, nil)
c.Me.Journal(ctx, "theses", nil)                                              // 論點列表
c.Me.UpdateJournal(ctx, "theses/<id>", map[string]any{"reason": "..."}, nil) // 容許 "/"，拒絕 ".."
c.Guide.Get(ctx, nil)                                                         // 功能指南，0 Kredit
```

Journal 路徑可以包含 `/`（例如 `theses/<id>`、`daily/2026-12-16`），傳送時不轉義。空段、`.`、`..`，或字母、數字、`_`、`-`、`.` 以外的字元會在發出請求前以 `error` 拒絕。其他新端點：`Screener.Brokers`、`Reference.ExtremeResults`。

### 分頁

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // 跟隨 meta.next_cursor，每頁 1,000 行（1 積分）
}
```

每頁 1 積分的收費適用於所有數據，但今日交易時段的成交數據除外（`trades`、`trades/summary`、`orderflow`、`big-trades`、`volume-profile`、`auction`、`flow-summary`、`pressure`）：每次 hit 收取 5 積分，每次最多使用 1,000 筆成交（預設為最新 1,000 筆，或 `from_time`/`to_time` 內的最新成交）。更早的成交以 `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq` 取得，每頁 5 積分。重複 hit 即使成交相同亦全額收費。此分頁不使用 `next_cursor`，iterator 不會跟隨。

其他收費：已結束交易時段的 trades、Order Flow 及 Big Trade 每頁 4 積分；`/market/eod` 每頁 10 積分；`/stocks/{symbol}/brokers/summary` 每次 3 積分。304 回應與完整回應同樣收費。WebSocket：`trades`/`orderflow`/`bigtrades`/`bookevents` 每秒 5 積分，`orderbook` 每秒 1 積分，`quote`/`index`/`picks` 每分鐘 1 積分，`heatmap`/`market` 每分鐘 5 積分；訂閱期間，每個沒有數據的完整分鐘仍按每個頻道每隻股票最少 1 積分收費；沒有訂閱的連線會在 15 分鐘後關閉（`idle_timeout`）。完整收費表及積分套餐：https://developers.papertobillion.com/docs/pricing

`ptb.LiveWindows` 按每 1,000 筆成交的窗口向前回溯今日時段，並自動填入 `before_seq`。**每頁 5 積分**，因此必須設定 `maxPages`（小於 1 視為 1）。當 `has_older` 為 false、`next_before_seq` 為 null、達到上限，或回應沒有 `live_window`（已結束時段：只返回一個回應）時停止。

```go
for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", nil, 3) {
    if err != nil { return err }
    lw := res.Meta.LiveWindow // nil = finished session
    _ = lw
}
```

### 積分、ETag 及 304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304，照常計費 */ }
```

`r.RateLimit` 包含 `Limit`、`Remaining` 及 `Reset`。

### 重試及冪等性

狀態 202、429、5xx（包括數據準備中時的 503 `preparing`；重試用盡後會匹配 `ErrDataPreparing`，而非 `ErrServer`）及網絡錯誤會自動重試（`WithMaxRetries(3)`），採用指數退避 + jitter（`WithBackoff`）。`Retry-After` 會被嚴格遵從。每次嘗試都有獨立的時限，預設為 `WithTimeout(30*time.Second)`（0 = 無限制）；`ctx` 限制整個呼叫。每個 request（GET、POST、PUT、PATCH、DELETE）都自動附帶 `Idempotency-Key`，每次重試保持不變。可透過 `ptb.IdempotencyKey("...")` 提供自訂 key。

### 批次及費用估算

```go
est, _ := c.Quota.Estimate(ctx, ptb.QuotaEstimateRequest{Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
}}, nil)
fmt.Println(est.Data.TotalMax) // 0 積分

res, err := c.Batch(ctx, ptb.BatchRequest{MaxCredits: 50, Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
    {ID: "o", Path: "/stocks/BBRI/ohlcv", Params: map[string]string{"from": "2026-11-01", "to": "2026-11-26"}},
}}, nil)
for _, it := range res.Data.Results { // res.Data.Status: COMPLETE, PARTIAL, FAILED
    var q ptb.StocksSymbolQuoteData
    if it.ID == "q" && it.Decode(&q) == nil { fmt.Println(q.Last) } // 失敗的 item：it.Err() / errors.Is
}
```

### 日期

日期和時間一律是字串（永久如此，v1 亦然）：日期為 `YYYY-MM-DD` WIB 交易日，時間戳為帶 `+07:00` 偏移的 ISO 8601。

### 錯誤

```go
_, err := c.Stocks.Quote(ctx, "XXXX", nil)
if errors.Is(err, ptb.ErrSymbolNotFound) { ... }
var ae *ptb.APIError
if errors.As(err, &ae) { fmt.Println(ae.Status, ae.Code, ae.RequestID, ae.DocsURL, ae.RetryAfter) }
```

可用的 sentinel：`ErrInvalidParams`、`ErrRangeTooLarge`、`ErrUnauthorized`、`ErrInsufficientCredits`、`ErrNotFound`、`ErrSymbolNotFound`、`ErrRateLimited`、`ErrDataPreparing` 及 `ErrServer`。網絡錯誤的型別為 `*ptb.ConnectionError`。

### WebSocket

```go
s, _ := ptb.NewStream()
defer s.Close()
s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, ptb.ChannelTrades, []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // 初始數據：只有最近 1,000 筆成交
s.Subscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) { // iter.Seq2[StreamMessage, error]
    if err != nil { log.Fatal(err) } // 例如 ptb.ErrMaxReconnects
    switch m.Type {
    case "event": fmt.Println(m.Symbol, *m.Seq, string(m.Data))
    case "error": fmt.Println(m.Error.Code, m.Error.Message) // *ptb.StreamError，stream 繼續運行
    }
}
s.Unsubscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"}) // 選項與 Subscribe 相同
```

選項：`ptb.NewStream(ptb.WithStreamURL(u), ptb.WithStreamAPIKey(k), ptb.WithStreamPingInterval(d), ptb.WithStreamBackoff(min, max), ptb.WithStreamMaxReconnects(n))`。Channel 列表：常數 `ptb.Channel*` 或 `ptb.Channels()`。

連線中斷時，SDK 會以退避方式重新連線，再對所有 channel 重新 `subscribe`。只有 `trades` channel 會由每隻股票最後的 `seq` 進行 `resume`（重發的成交每 1,000 筆收取 5 積分）；其他 channel 只會重新訂閱並從即時數據繼續。各 channel 收費列於 `spec/asyncapi.json`；例如 `picks` 每分鐘 1 積分（單一訂閱，不需 `symbols`），`bookevents` 每隻股票每秒 5 積分，沒有初始數據亦不支援 resume。連線閒置時會傳送 `ping`。

完整範例見 [`examples/`](examples)。

---

## 開發

```bash
npx @stoplight/prism-cli@5.14.2 mock -p 4010 spec/openapi.json &   # mock server from the contract
PTB_MOCK_URL=http://127.0.0.1:4010 go test -race ./...
go vet ./...
python3 scripts/generate.py --lang go --out endpoints_gen.go && gofmt -w endpoints_gen.go   # after spec/ changes
```

`endpoints_gen.go` 由 `spec/openapi.json` 產生。若未更新，CI 會失敗。

此 SDK 只是輕量客戶端，不含任何 PTB 分析邏輯。市場數據僅供參考，並非投資建議。

## 授權

MIT
