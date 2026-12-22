**Bahasa / Language:** [Indonesia](README.md) · [English](README.en.md) · [繁體中文（香港）](README.zh-hk.md) · [简体中文](README.zh-cn.md) · [한국어](README.ko.md) · [日本語](README.ja.md)

# PTB SDK for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/ealfarozi/ptb-sdk-go.svg)](https://pkg.go.dev/github.com/ealfarozi/ptb-sdk-go) [![Release](https://img.shields.io/github/v/tag/ealfarozi/ptb-sdk-go?label=version&sort=semver)](https://github.com/ealfarozi/ptb-sdk-go/releases) [![CI](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ealfarozi/ptb-sdk-go/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**PTB Public API** 공식 Go SDK: 인도네시아 증권거래소 주식 데이터 및 분석 (REST + WebSocket).

문서: https://developers.papertobillion.com

---

### 설치

```bash
go get github.com/ealfarozi/ptb-sdk-go
```

Go 1.23+가 필요합니다(`range`-over-func 이터레이터). 유일한 의존성은 `github.com/coder/websocket`입니다. 최신 Go 릴리스를 사용하세요: 표준 라이브러리의 보안 수정(예: `net/http`, `crypto/x509`)은 이 모듈이 아니라 여러분의 toolchain에서 옵니다.

### 빠른 시작

```bash
export PTB_API_KEY=ptbk_live_...
```

```go
import ptb "github.com/ealfarozi/ptb-sdk-go"

c, err := ptb.New() // PTB_API_KEY를 읽음; 또는 ptb.New(ptb.WithAPIKey(k))
q, err := c.Stocks.Quote(ctx, "BBCA", nil)
fmt.Println(q.Data.Last)
fmt.Println(*q.Billing.CreditsCharged, *q.Billing.BalanceAfter) // billing 블록
fmt.Println(*q.Billing.HeaderCharged, *q.Billing.HeaderRemaining) // X-PTB-Credits-* 헤더
```

### 전체 엔드포인트

| Path | Method |
|---|---|
| `GET /stocks/{symbol}/trades` | `c.Stocks.Trades(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"})` |
| `GET /stocks/{symbol}/brokers/summary` | `c.Stocks.BrokersSummary(ctx, "BBCA", nil)` |
| `GET /market/net-flow` | `c.Market.NetFlow(ctx, nil)` |
| `GET /indices/{code}` | `c.Indices.Get(ctx, "IHSG", &ptb.IndicesCodeParams{Interval: "1d"})` |
| `GET /compare` | `c.Compare(ctx, &ptb.CompareParams{Symbols: "BBCA,BBRI"})` |
| `POST /batch` | `c.Batch(ctx, ptb.BatchRequest{...}, nil)` |

86개 operation의 맵은 `ptb.Operations`에 있습니다. 선택적 숫자 파라미터는 포인터를 사용합니다(예: `Limit: ptb.Int(500)`). SDK에 아직 없는 엔드포인트는 `ptb.Do[T](c, ctx, "GET", "/path", url.Values{}, nil)`로 호출할 수 있습니다.

### 회원 기능

`c.Me.*` 메서드는 API 키 소유 계정의 데이터(Watchlist, Alert Autopilot, 알림, 차트 퀴즈, Journal)를 읽고 변경합니다. 접근 규칙은 웹 및 MCP와 같습니다. Prime이 끝났고 토큰이 없는 계정은 갱신할 때까지 403을 받습니다. Journal과 퀴즈는 활성 Prime과 스태프 전용입니다. 히트당 1 Kredit이며 거부된 요청은 차감되지 않습니다. Alert Autopilot 알림은 건당 Play 토큰 2개가 차감되므로 생성·재개 시 `"acceptCost": true`가 필요합니다.

```go
c.Me.UpdateWatchlist(ctx, map[string]any{"action": "add", "symbols": []string{"BBCA", "TLKM"}}, nil)
c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"})
c.Me.CreateAlert(ctx, map[string]any{"kind": "price", "symbol": "BBCA", "condition": "crossing_down",
	"price": 7000, "expiresDays": 7, "acceptCost": true}, nil)
c.Me.Journal(ctx, "theses", nil)                                              // 테시스 목록
c.Me.UpdateJournal(ctx, "theses/<id>", map[string]any{"reason": "..."}, nil) // "/" 허용, ".." 거부
c.Guide.Get(ctx, nil)                                                         // 기능 가이드, 0 Kredit
```

Journal 경로에는 `/`를 넣을 수 있으며(예: `theses/<id>`, `daily/2026-12-16`) 이스케이프 없이 전송됩니다. 빈 세그먼트, `.`, `..`, 또는 영문자·숫자·`_`·`-`·`.` 이외의 문자는 요청 전에 `error`로 거부됩니다. 그 밖의 새 엔드포인트: `Screener.Brokers`, `Reference.ExtremeResults`.

### 페이징

```go
for t, err := range c.Stocks.TradesIter(ctx, "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
    if err != nil { return err }
    _ = t.Lots // meta.next_cursor를 따라감, 페이지당 1,000행 (1 크레딧)
}
```

페이지당 1 크레딧 요금이 적용되며, 오늘 세션의 체결 데이터(`trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary`, `pressure`)는 예외입니다: hit당 5 크레딧이며, 한 hit는 최대 1,000건의 체결을 사용합니다(기본값은 최근 1,000건, 또는 `from_time`/`to_time` 안의 최근 체결). 더 오래된 체결은 `BeforeSeq` = `Meta.LiveWindow.NextBeforeSeq`로 가져오며 페이지당 5 크레딧입니다. 같은 체결이라도 다시 hit하면 전액 청구됩니다. 이 페이지는 `next_cursor`를 쓰지 않으므로 iterator가 따라가지 않습니다.

기타 요금: 종료된 세션의 trades, Order Flow, Big Trade는 페이지당 4 크레딧, `/market/eod`는 페이지당 10 크레딧, `/stocks/{symbol}/brokers/summary`는 호출당 3 크레딧입니다. 304 응답도 일반 응답과 동일하게 과금됩니다. WebSocket: `trades`/`orderflow`/`bigtrades`/`bookevents`는 초당 5 크레딧, `orderbook`은 초당 1 크레딧, `quote`/`index`/`picks`는 분당 1 크레딧, `heatmap`/`market`은 분당 5 크레딧입니다. 구독 중에는 데이터가 없는 1분마다 채널·종목별로 최소 1 크레딧이 과금되며, 구독이 없는 연결은 15분 후 종료됩니다(`idle_timeout`). 전체 요금표와 크레딧 플랜: https://developers.papertobillion.com/docs/pricing

`ptb.LiveWindows`는 오늘 세션을 1,000건 단위로 과거 방향으로 순회하며 `before_seq`를 자동으로 채웁니다. **페이지당 5 크레딧**이므로 `maxPages`는 필수입니다(1 미만은 1). `has_older`가 false, `next_before_seq`가 null, 상한 도달, 또는 `live_window`가 없는 응답(종료된 세션: 응답 1개)에서 멈춥니다.

```go
for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", nil, 3) {
    if err != nil { return err }
    lw := res.Meta.LiveWindow // nil = finished session
    _ = lw
}
```

### 크레딧, ETag, 304

```go
a, _ := c.Market.NetFlow(ctx, nil)
b, _ := c.Market.NetFlow(ctx, nil, ptb.IfNoneMatch(a.ETag))
if b.NotModified { /* 304, 일반 응답과 동일하게 과금 */ }
```

`r.RateLimit`에는 `Limit`, `Remaining`, `Reset`이 있습니다.

### 재시도와 멱등성

상태 202, 429, 5xx(데이터 준비 중의 503 `preparing` 포함; 재시도가 소진되면 `ErrServer`가 아니라 `ErrDataPreparing`과 일치), 네트워크 오류는 지수 백오프 + jitter(`WithBackoff`)로 자동 재시도됩니다(`WithMaxRetries(3)`). `Retry-After`는 정확히 따릅니다. 각 시도에는 자체 시간 제한이 있으며 기본값은 `WithTimeout(30*time.Second)`입니다(0 = 제한 없음). `ctx`는 호출 전체를 제한합니다. 모든 request(GET, POST, PUT, PATCH, DELETE)에는 재시도마다 동일한 `Idempotency-Key`가 자동으로 붙습니다. `ptb.IdempotencyKey("...")`로 직접 key를 줄 수 있습니다.

### 배치와 비용 추정

```go
est, _ := c.Quota.Estimate(ctx, ptb.QuotaEstimateRequest{Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
}}, nil)
fmt.Println(est.Data.TotalMax) // 0 크레딧

res, err := c.Batch(ctx, ptb.BatchRequest{MaxCredits: 50, Items: []ptb.BatchItem{
    {ID: "q", Path: "/stocks/BBCA/quote"},
    {ID: "o", Path: "/stocks/BBRI/ohlcv", Params: map[string]string{"from": "2026-11-01", "to": "2026-11-26"}},
}}, nil)
for _, it := range res.Data.Results { // res.Data.Status: COMPLETE, PARTIAL, FAILED
    var q ptb.StocksSymbolQuoteData
    if it.ID == "q" && it.Decode(&q) == nil { fmt.Println(q.Last) } // 실패한 item: it.Err() / errors.Is
}
```

### 날짜

날짜와 시간은 항상 문자열입니다(영구적이며 v1에서도 동일): 날짜는 WIB 거래일 `YYYY-MM-DD`, 타임스탬프는 `+07:00` 오프셋이 붙은 ISO 8601입니다.

### 오류

```go
_, err := c.Stocks.Quote(ctx, "XXXX", nil)
if errors.Is(err, ptb.ErrSymbolNotFound) { ... }
var ae *ptb.APIError
if errors.As(err, &ae) { fmt.Println(ae.Status, ae.Code, ae.RequestID, ae.DocsURL, ae.RetryAfter) }
```

사용 가능한 sentinel: `ErrInvalidParams`, `ErrRangeTooLarge`, `ErrUnauthorized`, `ErrInsufficientCredits`, `ErrNotFound`, `ErrSymbolNotFound`, `ErrRateLimited`, `ErrDataPreparing`, `ErrServer`. 네트워크 오류는 `*ptb.ConnectionError`입니다.

### WebSocket

```go
s, _ := ptb.NewStream()
defer s.Close()
s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
s.Subscribe(ctx, ptb.ChannelTrades, []string{"TLKM"}, &ptb.SubscribeOptions{Extra: map[string]any{"backlog": 1000}}) // 초기 데이터: 최근 1,000건 체결만
s.Subscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"})
for m, err := range s.Messages(ctx) { // iter.Seq2[StreamMessage, error]
    if err != nil { log.Fatal(err) } // 예: ptb.ErrMaxReconnects
    switch m.Type {
    case "event": fmt.Println(m.Symbol, *m.Seq, string(m.Data))
    case "error": fmt.Println(m.Error.Code, m.Error.Message) // *ptb.StreamError, stream은 계속 실행됨
    }
}
s.Unsubscribe(ctx, ptb.ChannelOrderflow, []string{"BBCA"}, &ptb.SubscribeOptions{TF: "1m"}) // Subscribe와 같은 옵션
```

옵션: `ptb.NewStream(ptb.WithStreamURL(u), ptb.WithStreamAPIKey(k), ptb.WithStreamPingInterval(d), ptb.WithStreamBackoff(min, max), ptb.WithStreamMaxReconnects(n))`. Channel 목록: 상수 `ptb.Channel*` 또는 `ptb.Channels()`.

연결이 끊기면 SDK는 백오프로 다시 연결한 뒤 모든 channel에 다시 `subscribe`합니다. `trades` channel만 종목별 마지막 `seq`부터 `resume`됩니다(재전송된 체결은 1,000건당 5 크레딧). 다른 channel은 단순히 다시 구독되어 실시간 데이터부터 이어집니다. channel별 요금은 `spec/asyncapi.json`에 있습니다. 예를 들어 `picks`는 분당 1 크레딧(구독 하나, `symbols` 없음), `bookevents`는 종목당 초당 5 크레딧이며 초기 데이터와 resume이 없습니다. 연결이 유휴 상태이면 `ping`을 보냅니다.

전체 예제는 [`examples/`](examples)에 있습니다.

---

## 개발

```bash
npx @stoplight/prism-cli@5.14.2 mock -p 4010 spec/openapi.json &   # mock server from the contract
PTB_MOCK_URL=http://127.0.0.1:4010 go test -race ./...
go vet ./...
python3 scripts/generate.py --lang go --out endpoints_gen.go && gofmt -w endpoints_gen.go   # after spec/ changes
```

`endpoints_gen.go`는 `spec/openapi.json`에서 생성됩니다. 최신 상태가 아니면 CI가 실패합니다.

이 SDK는 얇은 클라이언트일 뿐이며 PTB 분석 로직을 포함하지 않습니다. 시장 데이터는 정보이며 투자 조언이 아닙니다.

## 라이선스

MIT
