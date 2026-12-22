**Bahasa / Language:** [Indonesia](README.md) · [English](README.en.md) · [繁體中文（香港）](README.zh-hk.md) · [简体中文](README.zh-cn.md) · [한국어](README.ko.md) · [日本語](README.ja.md)

# PTB SDK for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/ealfarozi/ptb-sdk-go.svg)](https://pkg.go.dev/github.com/ealfarozi/ptb-sdk-go) [![Release](https://img.shields.io/github/v/tag/ealfarozi/ptb-sdk-go?label=version&sort=semver)](https://github.com/ealfarozi/ptb-sdk-go/releases) [![CI](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**PTB Public API** 官方 Go SDK：印尼证券交易所股票数据与分析（REST + WebSocket）。

文档：https://developers.papertobillion.com

---

### 安装

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

需要 Go 1.23+（`range`-over-func 迭代器）。唯一的依赖是 `github.com/coder/websocket`。请使用最新的 Go 版本：标准库的安全修复（例如 `net/http`、`crypto/x509`）来自你的 toolchain，而不是本模块。

### 快速开始

```bash
export PTB_API_KEY=ptbk_live_...
```

```go
import ptb "github.com/ealfarozi/ptb-sdk-go"

c, err := ptb.New() // 读取 PTB_API_KEY；或 ptb.New(ptb.WithAPIKey(k))
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
fmt.Println(q.Data.Last)
fmt.Println(*q.Billing.CreditsCharged, *q.Billing.BalanceAfter) // billing 区块
fmt.Println(*q.Billing.HeaderCharged, *q.Billing.HeaderRemaining) // X-PTB-Credits-* header
```

### 所有端点

| Path | Method |
|---|---|
| `GET /stocks/{symbol}/trades` | `c.Stocks.Trades(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"})` |
| `GET /stocks/{symbol}/brokers/summary` | `c.Stocks.BrokersSummary(ctx, "BBCA", nil)` |
| `GET /market/net-flow` | `c.Market.NetFlow(ctx, nil)` |
| `GET /indices/{code}` | `c.Indices.Get(ctx, "IHSG", &ptb.IndicesCodeParams{Interval: "1d"})` |
| `GET /compare` | `c.Compare(ctx, &ptb.CompareParams{Symbols: "BBCA,BBRI"})` |
| `POST /batch` | `c.Batch(ctx, ptb.BatchRequest{...}, nil)` |

86 个操作的映射表在 `ptb.Operations`。可选的数值参数使用指针，例如 `Limit: ptb.Int(500)`。SDK 尚未收录的端点可以用 `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)` 调用。

### 会员功能

`c.Me.*` 方法读取和修改 API 密钥所属账户的数据（Watchlist、Alert Autopilot、通知、图表测验、Journal），访问规则与网页版和 MCP 相同。Prime 已到期且没有代币的账户在续费前返回 403；Journal 和测验仅限有效 Prime 会员和员工。每次调用 1 Kredit，被拒绝的请求不扣费。每条 Alert Autopilot 通知扣 2 个 Play 代币，因此创建或恢复时必须传 `"acceptCost": true`。

```go
c.Me.UpdateWatchlist(ctx, map[string]any{"action": "add", "symbols": []string{"BBCA", "TLKM"}}, nil)
c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"})
c.Me.CreateAlert(ctx, map[string]any{"kind": "price", "symbol": "BBCA", "condition": "crossing_down",
	"price": 7000, "expiresDays": 7, "acceptCost": true}, nil)
c.Me.Journal(ctx, "theses", nil)                                              // 论点列表
c.Me.UpdateJournal(ctx, "theses/<id>", map[string]any{"reason": "..."}, nil) // 允许 "/"，拒绝 ".."
c.Guide.Get(ctx, nil)                                                         // 功能指南，0 Kredit
```

Journal 路径可以包含 `/`（例如 `theses/<id>`、`daily/2026-12-16`），发送时不转义。空段、`.`、`..`，或字母、数字、`_`、`-`、`.` 以外的字符会在发出请求前以 `error` 拒绝。其他新端点：`Screener.Brokers`、`Reference.ExtremeResults`。

### 分页

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // 跟随 meta.next_cursor，每页 1,000 行（1 积分）
}
```

每页 1 积分的收费适用于所有数据，但今日交易时段的成交数据除外（`trades`、`trades/summary`、`orderflow`、`big-trades`、`volume-profile`、`auction`、`flow-summary`、`pressure`）：每次 hit 收取 5 积分，每次最多使用 1,000 笔成交（默认为最新 1,000 笔，或 `from_time`/`to_time` 内的最新成交）。更早的成交用 `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq` 获取，每页 5 积分。重复 hit 即使成交相同也全额收费。这种分页不使用 `next_cursor`，iterator 不会跟随。

其他费率：已结束交易时段的 trades、Order Flow 与 Big Trade 每页 4 积分；`/market/eod` 每页 10 积分；`/stocks/{symbol}/brokers/summary` 每次 3 积分。304 响应与完整响应同样计费。WebSocket：`trades`/`orderflow`/`bigtrades`/`bookevents` 每秒 5 积分，`orderbook` 每秒 1 积分，`quote`/`index`/`picks` 每分钟 1 积分，`heatmap`/`market` 每分钟 5 积分；订阅期间，每个没有数据的完整分钟仍按每个频道每只股票至少 1 积分计费；没有订阅的连接会在 15 分钟后关闭（`idle_timeout`）。完整费率与积分套餐：https://developers.papertobillion.com/docs/pricing

`ptb.LiveWindows` 按每 1,000 笔成交的窗口向前回溯今日时段，并自动填入 `before_seq`。**每页 5 积分**，因此必须设置 `maxPages`（小于 1 视为 1）。当 `has_older` 为 false、`next_before_seq` 为 null、达到上限，或响应没有 `live_window`（已结束时段：只返回一个响应）时停止。

```go
for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", nil, 3) {
    if err != nil { return err }
    lw := res.Meta.LiveWindow // nil = finished session
    _ = lw
}
```

### 积分、ETag 与 304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304，照常计费 */ }
```

`r.RateLimit` 包含 `Limit`、`Remaining` 和 `Reset`。

### 重试与幂等性

状态 202、429、5xx（包括数据准备中时的 503 `preparing`；重试用尽后匹配 `ErrDataPreparing`，而不是 `ErrServer`）以及网络错误会自动重试（`WithMaxRetries(3)`），采用指数退避 + jitter（`WithBackoff`）。`Retry-After` 会被严格遵循。每次尝试都有独立的时限，默认为 `WithTimeout(30*time.Second)`（0 = 无限制）；`ctx` 限制整个调用。每个 request（GET、POST、PUT、PATCH、DELETE）都自动携带 `Idempotency-Key`，每次重试保持不变。可以通过 `ptb.IdempotencyKey("...")` 提供自定义 key。

### 批量与费用估算

```go
est, _ := c.Quota.Estimate(ctx, ptb.QuotaEstimateRequest{Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
}}, nil)
fmt.Println(est.Data.TotalMax) // 0 积分

res, err := c.Batch(ctx, ptb.BatchRequest{MaxCredits: 50, Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
    {ID: "o", Path: "/stocks/BBRI/ohlcv", Params: map[string]string{"from": "2026-11-01", "to": "2026-11-26"}},
}}, nil)
for _, it := range res.Data.Results { // res.Data.Status: COMPLETE, PARTIAL, FAILED
    var q ptb.StocksSymbolQuoteData
    if it.ID == "q" && it.Decode(&q) == nil { fmt.Println(q.Last) } // 失败的 item：it.Err() / errors.Is
}
```

### 日期

日期和时间始终是字符串（永久如此，v1 也一样）：日期为 `YYYY-MM-DD` WIB 交易日，时间戳为带 `+07:00` 偏移的 ISO 8601。

### 错误

```go
_, err := c.Stocks.Quote(ctx, "XXXX", nil)
if errors.Is(err, ptb.ErrSymbolNotFound) { ... }
var ae *ptb.APIError
if errors.As(err, &ae) { fmt.Println(ae.Status, ae.Code, ae.RequestID, ae.DocsURL, ae.RetryAfter) }
```

可用的 sentinel：`ErrInvalidParams`、`ErrRangeTooLarge`、`ErrUnauthorized`、`ErrInsufficientCredits`、`ErrNotFound`、`ErrSymbolNotFound`、`ErrRateLimited`、`ErrDataPreparing` 和 `ErrServer`。网络错误的类型为 `*ptb.ConnectionError`。

### WebSocket

```go
s, _ := ptb.NewStream()
defer s.Close()
s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, ptb.ChannelTrades, []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // 初始数据：仅最近 1,000 笔成交
s.Subscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) { // iter.Seq2[StreamMessage, error]
    if err != nil { log.Fatal(err) } // 例如 ptb.ErrMaxReconnects
    switch m.Type {
    case "event": fmt.Println(m.Symbol, *m.Seq, string(m.Data))
    case "error": fmt.Println(m.Error.Code, m.Error.Message) // *ptb.StreamError，stream 继续运行
    }
}
s.Unsubscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"}) // 选项与 Subscribe 相同
```

选项：`ptb.NewStream(ptb.WithStreamURL(u), ptb.WithStreamAPIKey(k), ptb.WithStreamPingInterval(d), ptb.WithStreamBackoff(min, max), ptb.WithStreamMaxReconnects(n))`。Channel 列表：常量 `ptb.Channel*` 或 `ptb.Channels()`。

连接断开时，SDK 会以退避方式重新连接，然后对所有 channel 重新 `subscribe`。只有 `trades` channel 会从每只股票最后的 `seq` 进行 `resume`（重发的成交每 1,000 笔收取 5 积分）；其他 channel 只会重新订阅并从实时数据继续。各 channel 的收费列在 `spec/asyncapi.json` 中；例如 `picks` 每分钟 1 积分（单个订阅，不需要 `symbols`），`bookevents` 每只股票每秒 5 积分，没有初始数据，也不支持 resume。连接空闲时会发送 `ping`。

完整示例见 [`examples/`](examples)。

---

## 开发

```bash
npx @stoplight/prism-cli@5.14.2 mock -p 4010 spec/openapi.json &   # mock server from the contract
PTB_MOCK_URL=http://127.0.0.1:4010 go test -race ./...
go vet ./...
python3 scripts/generate.py --lang go --out endpoints_gen.go && gofmt -w endpoints_gen.go   # after spec/ changes
```

`endpoints_gen.go` 由 `spec/openapi.json` 生成。若未更新，CI 会失败。

此 SDK 只是轻量客户端，不包含任何 PTB 分析逻辑。市场数据仅供参考，并非投资建议。

## 许可证

MIT
