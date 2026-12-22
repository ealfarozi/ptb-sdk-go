**Bahasa / Language:** [Indonesia](README.md) · [English](README.en.md) · [繁體中文（香港）](README.zh-hk.md) · [简体中文](README.zh-cn.md) · [한국어](README.ko.md) · [日本語](README.ja.md)

# PTB SDK for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/ealfarozi/ptb-sdk-go.svg)](https://pkg.go.dev/github.com/ealfarozi/ptb-sdk-go) [![Release](https://img.shields.io/github/v/tag/ealfarozi/ptb-sdk-go?label=version&sort=semver)](https://github.com/ealfarozi/ptb-sdk-go/releases) [![CI](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**PTB Public API** 公式 Go SDK：インドネシア証券取引所の株式データと分析（REST + WebSocket）。

ドキュメント：https://developers.papertobillion.com

---

### インストール

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

Go 1.23+ が必要です（`range`-over-func イテレータ）。唯一の依存関係は `github.com/coder/websocket` です。最新の Go リリースを使ってください：標準ライブラリのセキュリティ修正（例：`net/http`、`crypto/x509`）は、このモジュールではなくお使いの toolchain から提供されます。

### クイックスタート

```bash
export PTB_API_KEY=ptbk_live_...
```

```go
import ptb "github.com/ealfarozi/ptb-sdk-go"

c, err := ptb.New() // PTB_API_KEY を読み込む。または ptb.New(ptb.WithAPIKey(k))
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
fmt.Println(q.Data.Last)
fmt.Println(*q.Billing.CreditsCharged, *q.Billing.BalanceAfter) // billing ブロック
fmt.Println(*q.Billing.HeaderCharged, *q.Billing.HeaderRemaining) // X-PTB-Credits-* ヘッダー
```

### 全エンドポイント

| Path | Method |
|---|---|
| `GET /stocks/{symbol}/trades` | `c.Stocks.Trades(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"})` |
| `GET /stocks/{symbol}/brokers/summary` | `c.Stocks.BrokersSummary(ctx, "BBCA", nil)` |
| `GET /market/net-flow` | `c.Market.NetFlow(ctx, nil)` |
| `GET /indices/{code}` | `c.Indices.Get(ctx, "IHSG", &ptb.IndicesCodeParams{Interval: "1d"})` |
| `GET /compare` | `c.Compare(ctx, &ptb.CompareParams{Symbols: "BBCA,BBRI"})` |
| `POST /batch` | `c.Batch(ctx, ptb.BatchRequest{...}, nil)` |

86 個の operation のマップは `ptb.Operations` にあります。任意の数値パラメータはポインタを使います（例：`Limit: ptb.Int(500)`）。SDK にまだないエンドポイントは `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)` で呼び出せます。

### メンバー機能

`c.Me.*` メソッドは API キー所有者のアカウントのデータ（Watchlist、Alert Autopilot、通知、チャートクイズ、Journal）を読み書きします。アクセスルールは Web と MCP と同じです。Prime が終了しトークンのないアカウントは更新まで 403 になります。Journal とクイズは有効な Prime とスタッフのみ。1 ヒット 1 Kredit、拒否されたリクエストは課金されません。Alert Autopilot の通知は 1 件ごとに Play トークン 2 枚を消費するため、作成・再開時は `"acceptCost": true` が必須です。

```go
c.Me.UpdateWatchlist(ctx, map[string]any{"action": "add", "symbols": []string{"BBCA", "TLKM"}}, nil)
c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"})
c.Me.CreateAlert(ctx, map[string]any{"kind": "price", "symbol": "BBCA", "condition": "crossing_down",
	"price": 7000, "expiresDays": 7, "acceptCost": true}, nil)
c.Me.Journal(ctx, "theses", nil)                                              // テーシス一覧
c.Me.UpdateJournal(ctx, "theses/<id>", map[string]any{"reason": "..."}, nil) // "/" 可、".." は拒否
c.Guide.Get(ctx, nil)                                                         // 機能ガイド、0 Kredit
```

Journal のパスには `/` を含められ（例: `theses/<id>`、`daily/2026-12-16`）、エスケープせずに送信されます。空、`.`、`..` のセグメントや、英数字・`_`・`-`・`.` 以外の文字はリクエスト前に `error` で拒否されます。その他の新エンドポイント: `Screener.Brokers`、`Reference.ExtremeResults`。

### ページング

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // meta.next_cursor をたどる、1 ページ 1,000 行（1 クレジット）
}
```

1 ページあたり 1 クレジットの料金が適用されますが、本日のセッションの約定データ（`trades`、`trades/summary`、`orderflow`、`big-trades`、`volume-profile`、`auction`、`flow-summary`、`pressure`）は例外です：1 hit あたり 5 クレジットで、1 hit が使う約定は最大 1,000 件です（既定は直近 1,000 件、または `from_time`/`to_time` 内の直近分）。それより古い約定は `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq` で取得し、1 ページあたり 5 クレジットです。同じ約定でも再度の hit は全額課金されます。このページングは `next_cursor` を使わないため、iterator は追跡しません。

その他の料金：終了したセッションの trades・Order Flow・Big Trade は 1 ページ 4 クレジット、`/market/eod` は 1 ページ 10 クレジット、`/stocks/{symbol}/brokers/summary` は 1 回 3 クレジットです。304 レスポンスも通常のレスポンスと同じく課金されます。WebSocket：`trades`/`orderflow`/`bigtrades`/`bookevents` は毎秒 5 クレジット、`orderbook` は毎秒 1 クレジット、`quote`/`index`/`picks` は毎分 1 クレジット、`heatmap`/`market` は毎分 5 クレジットです。購読中はデータのない 1 分ごとにも、チャネル・銘柄ごとに最低 1 クレジットが課金されます。購読のない接続は 15 分後に切断されます（`idle_timeout`）。料金一覧とクレジットプラン：https://developers.papertobillion.com/docs/pricing

`ptb.LiveWindows` は本日のセッションを 1,000 件ずつ過去へさかのぼり、`before_seq` を自動で設定します。**1 ページ 5 クレジット**のため `maxPages` は必須です（1 未満は 1）。`has_older` が false、`next_before_seq` が null、上限到達、または `live_window` のない応答（終了済みセッション：1 応答のみ）で停止します。

```go
for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", nil, 3) {
    if err != nil { return err }
    lw := res.Meta.LiveWindow // nil = finished session
    _ = lw
}
```

### クレジット、ETag、304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304、通常どおり課金 */ }
```

`r.RateLimit` には `Limit`、`Remaining`、`Reset` が入ります。

### リトライと冪等性

ステータス 202、429、5xx（データ準備中の 503 `preparing` を含む。リトライを使い切ると `ErrServer` ではなく `ErrDataPreparing` に一致）、ネットワークエラーは、指数バックオフ + jitter（`WithBackoff`）で自動的にリトライされます（`WithMaxRetries(3)`）。`Retry-After` には正確に従います。各試行には個別の制限時間があり、デフォルトは `WithTimeout(30*time.Second)`（0 = 無制限）です。`ctx` は呼び出し全体を制限します。すべての request（GET、POST、PUT、PATCH、DELETE）に、リトライ間で同一の `Idempotency-Key` が自動で付与されます。独自の key は `ptb.IdempotencyKey("...")` で渡せます。

### バッチとコスト見積もり

```go
est, _ := c.Quota.Estimate(ctx, ptb.QuotaEstimateRequest{Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
}}, nil)
fmt.Println(est.Data.TotalMax) // 0 クレジット

res, err := c.Batch(ctx, ptb.BatchRequest{MaxCredits: 50, Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
    {ID: "o", Path: "/stocks/BBRI/ohlcv", Params: map[string]string{"from": "2026-11-01", "to": "2026-11-26"}},
}}, nil)
for _, it := range res.Data.Results { // res.Data.Status: COMPLETE, PARTIAL, FAILED
    var q ptb.StocksSymbolQuoteData
    if it.ID == "q" && it.Decode(&q) == nil { fmt.Println(q.Last) } // 失敗した item：it.Err() / errors.Is
}
```

### 日付

日付と時刻は常に文字列です（恒久的で、v1 でも同じ）：日付は WIB の営業日 `YYYY-MM-DD`、タイムスタンプは `+07:00` オフセット付きの ISO 8601 です。

### エラー

```go
_, err := c.Stocks.Quote(ctx, "XXXX", nil)
if errors.Is(err, ptb.ErrSymbolNotFound) { ... }
var ae *ptb.APIError
if errors.As(err, &ae) { fmt.Println(ae.Status, ae.Code, ae.RequestID, ae.DocsURL, ae.RetryAfter) }
```

利用可能な sentinel：`ErrInvalidParams`、`ErrRangeTooLarge`、`ErrUnauthorized`、`ErrInsufficientCredits`、`ErrNotFound`、`ErrSymbolNotFound`、`ErrRateLimited`、`ErrDataPreparing`、`ErrServer`。ネットワークエラーは `*ptb.ConnectionError` です。

### WebSocket

```go
s, _ := ptb.NewStream()
defer s.Close()
s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, ptb.ChannelTrades, []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // 初期データ：直近 1,000 件の約定のみ
s.Subscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) { // iter.Seq2[StreamMessage, error]
    if err != nil { log.Fatal(err) } // 例：ptb.ErrMaxReconnects
    switch m.Type {
    case "event": fmt.Println(m.Symbol, *m.Seq, string(m.Data))
    case "error": fmt.Println(m.Error.Code, m.Error.Message) // *ptb.StreamError、stream は動作を続ける
    }
}
s.Unsubscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"}) // Subscribe と同じオプション
```

オプション：`ptb.NewStream(ptb.WithStreamURL(u), ptb.WithStreamAPIKey(k), ptb.WithStreamPingInterval(d), ptb.WithStreamBackoff(min, max), ptb.WithStreamMaxReconnects(n))`。Channel 一覧：定数 `ptb.Channel*` または `ptb.Channels()`。

接続が切れると、SDK はバックオフしながら再接続し、すべての channel に再度 `subscribe` します。銘柄ごとの最後の `seq` から `resume` されるのは `trades` channel のみです（再送された約定は 1,000 件あたり 5 クレジット）。他の channel は単に再購読され、リアルタイムデータから続きます。channel ごとの料金は `spec/asyncapi.json` に記載されています。例えば `picks` は 1 分あたり 1 クレジット（購読は 1 つ、`symbols` なし）、`bookevents` は銘柄ごとに 1 秒あたり 5 クレジットで、初期データも resume もありません。接続がアイドル状態のときは `ping` を送ります。

完全な例は [`examples/`](examples) にあります。

---

## 開発

```bash
npx @stoplight/prism-cli@5.14.2 mock -p 4010 spec/openapi.json &   # mock server from the contract
PTB_MOCK_URL=http://127.0.0.1:4010 go test -race ./...
go vet ./...
python3 scripts/generate.py --lang go --out endpoints_gen.go && gofmt -w endpoints_gen.go   # after spec/ changes
```

`endpoints_gen.go` は `spec/openapi.json` から生成されます。最新でない場合、CI は失敗します。

この SDK は薄いクライアントにすぎず、PTB の分析ロジックは含みません。市場データは情報であり、投資助言ではありません。

## ライセンス

MIT
