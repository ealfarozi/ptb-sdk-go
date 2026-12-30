# Changelog

## 0.7.0 — 2026-12-30

- `Market.NetFlow` takes `From` and `To` (YYYY-MM-DD, up to 370 days, instead of `date`): Aggressive Buy (HAKA), Aggressive Sell (HAKI), auction value and Big Trade counts of every session in the range, today's included, summed per stock. New fields: `sessions`, `first_session`, `last_session`, `missing_sessions` (sessions whose data is not ready and is therefore not summed yet) and `rows[].sessions_traded`. Still 1 Kredit per hit.
- Docs: descriptions of the chart quiz endpoints (`/me/episodes`) synced with the API.

## 0.6.0 — 2026-12-30

- Parameters now match exactly what the API reads:
  - Added: `limit`/`cursor` on daily and per-minute series (`/market/foreign-flow`, `/reference/calendar`; already present on OHLCV, stock foreign flow, index candles, pressure and broker inventory, where the API now applies them), `from`/`to` on both quadrants and `/picks/stats`, `order` on `/account/usage`, and the filters of `/stocks/{symbol}/scripless` (`event_type`, `min_lots`, `min_pct_outstanding`, `sort`, `order`).
  - `/radar/technical` reads `date`, so past sessions work.
  - Removed parameters the API never read, so they only looked like they worked: `fields` everywhere except `/market/eod` and `/stocks/{symbol}/trades`, `sector` on `/market/eod`, `date` on broker flow, `period` on stock foreign flow, `limit`/`cursor` on volume profile. Remove them from your calls when upgrading; results do not change.
- Docs: `GET /stocks/{symbol}/quote`: `board_type` can now be `acceleration` (Papan Akselerasi), whose `ara`/`arb` are 10% up/down; on the Acceleration and Special Monitoring boards, prices of Rp1–10 move at most Rp1. The regular board `arb` text now says 7%.

## 0.5.1 — 2026-12-22

- Docs only, no API or behaviour change. Pricing text matches the current PTB Developers rules: a 304 (ETag match) is billed like a full response (README, docstrings, `etag` example, and spec no longer say "0 Kredit"); README lists the other REST rates (finished-session trades/Order Flow/Big Trade 4 Kredit per page, `/market/eod` 10 per page, broker summary 3 per hit), WebSocket per-second/per-minute rates, the minimum 1 Kredit per minute per channel per symbol while subscribed, and the 15-minute `idle_timeout`, with a link to https://developers.papertobillion.com/docs/pricing.
- `batch` item limits now use the current plan names: Starter 10, Builder 25, Scale 50, Business 100.
- Spec synced with the PTB Public API (adds `x-codeSamples`).

## 0.5.0 — 2026-12-21

- Field names that say their data basis (old names stay as aliases, nothing removed):
  - Foreign Investor (investor type on each trade): `foreign_investor_buy`/`_sell`/`_net` (EOD, foreign flow per stock and per symbol, trades `investors`), `foreign_investor_today`/`_week`/`_month`/`_history` (market flow), `foreignInvestorNet`/`foreignInvestorNet5` (episodes).
  - Foreign Broker (FOREIGN_BROKER list, by ownership of the securities firm): `is_foreign_broker` (brokers summary/flow/top, reference brokers), `foreign_broker_net`/`non_foreign_broker_net` (brokers flow), `isBestBrokerForeignBroker` (screener).
- Docs say "Foreign Investor" or "Foreign Broker" instead of a bare "foreign/asing". `GET /brokers/foreign` is the Foreign Broker list and is not the basis of foreign flow.

- `Stocks.Ohlcv`: `interval` now accepts `1w` (weekly) and `1mo` (monthly) besides `1d`. Weekly/monthly rows add `start` (first trading day) and `days` (trading days) to the JSON; `date` is the period's last trading day, `prev` the close before it, `value` the sum over the period. Range per request: up to 730 days (1w) or 1,830 days (1mo). Spec synced with the PTB Public API.

## 0.4.3 — 2026-12-18

- New `ptb.LiveWindows[T](c, ctx, path, query, maxPages, opts...)` returns `iter.Seq2[*Response[T], error]` that walks today's session backwards over `meta.live_window`, setting `before_seq = next_before_seq` on each request. Every page is a 5 Kredit hit, so `maxPages` is required (values below 1 mean 1). Stops when `has_older` is false, `next_before_seq` is null, the cap is reached, or the response has no `live_window` (finished session: that one response is yielded).

## 0.4.2 — 2026-12-17

- Live REST billed per hit: today's session on `trades`, `trades/summary`, `orderflow`, `big-trades`, `volume-profile`, `auction`, `flow-summary` and `pressure` costs a flat 5 Kredit per hit and uses at most 1,000 trades (default the latest; or the latest inside `from_time`/`to_time`). Repeat hits are charged in full; there is no more "already paid" deduction. Book events today: 5 Kredit per hit. Finished sessions stay 1 Kredit per page; WebSocket is unchanged.
- New optional query parameter `BeforeSeq` on those 8 endpoints: pass `meta.live_window.next_before_seq` to fetch the next older 1,000 trades (5 Kredit per page). The iterators follow `next_cursor` only and do not follow `before_seq`.
- New `Meta.LiveWindow` (type `LiveWindow`) for `meta.live_window` = `{from_seq, to_seq, trades, session_trades, has_older, next_before_seq}`.
- Spec synced with the Public API of 2026-12-17: `cursor` on `/market/premarket-auction` and `/indices/activity`; WebSocket snapshot descriptions (max 1,000 rows per message).

## 0.4.1 — 2026-12-16

- Spec synced: member history has no time window anymore (every stored day); one request returns at most 1,000 rows, and daily per-broker/stock series take at most 180 days per request. Endpoint descriptions updated.
- `BatchItem.Params` is now `ParamMap` (still a `map[string]string`, so map literals keep working); decoding JSON accepts numbers and booleans such as `"limit": 1000`.

## 0.4.0 — 2026-12-16

- Spec synced with the Public API of 2026-12-16: 16 new operations.
- Member features (`/me`), for the account that owns the API key and with the same access rules as the web app and MCP: an account whose Prime ended and that has no tokens gets 403 until renewed; Journal and quiz are for active Prime and staff only. 1 Kredit per hit; refused requests are not charged.
  - Watchlist: `Me.UpdateWatchlist`.
  - Alert Autopilot: `Me.Alerts`, `Me.CreateAlert`, `Me.UpdateAlert`, `Me.DeleteAlert`.
  - Notifications: `Me.Notifications`, `Me.MarkNotificationsRead`.
  - Chart quiz: `Me.CreateEpisode`, `Me.RevealEpisode`.
  - Journal: `Me.Journal`, `Me.CreateJournal`, `Me.UpdateJournal`, `Me.DeleteJournal`. `path` may contain `/` (e.g. `theses/<id>`) and is sent unescaped; empty, `.` and `..` segments and characters other than letters, digits, `_`, `-`, `.` return an error before any request.
- `Guide.Get` (`GET /guide`, 0 Kredit), `Screener.Brokers`, `Reference.ExtremeResults`.
- PUT/PATCH/DELETE operations; `Content-Type: application/json` is also sent for PUT and PATCH. Writes accept `IdempotencyKey(...)` (generated automatically when omitted, reused across retries).
- `errors.Is(err, ErrInvalidParams)` also matches the legacy code `invalid_param`.
- New codes and sentinels: `access_blocked` (403) → `ErrAccessBlocked`, `idempotency_in_progress` (409) → `ErrIdempotencyInProgress`.

## 0.3.0 — 2026-12-09

Pre-1.0 breaking release: the API is being settled before the v1 import path is locked.

Breaking changes:

- Stream options renamed to the `With` style: `StreamURL`, `StreamAPIKey`, `StreamPingInterval`, `StreamBackoff`, `StreamMaxReconnects` → `WithStreamURL`, `WithStreamAPIKey`, `WithStreamPingInterval`, `WithStreamBackoff`, `WithStreamMaxReconnects`.
- `Stream.Messages` returns `iter.Seq2[StreamMessage, error]`; exhausting `WithStreamMaxReconnects` yields `ErrMaxReconnects`.
- `Stream.Unsubscribe(ctx, channel, symbols, *SubscribeOptions)` takes the same options as `Subscribe` (was a `tf string`).
- `StreamMessage.Error` is `*StreamError` (implements `error`); `StreamMessage.Channel` is a `Channel`.
- `var Channels []string` replaced by `type Channel string`, constants `ChannelTrades` … `ChannelPicks`, and `func Channels() []Channel` (returns a copy). `Subscribe`, `Unsubscribe`, `Resume`, `LastSeq` take a `Channel` (untyped string constants still compile).
- Removed `CodeDataPreparingLegacy` and the HTTP 202 `data_preparing` mapping: only HTTP 503 `preparing` matches `ErrDataPreparing`. HTTP 202 is still retried with backoff.
- `Batch` takes a `BatchRequest` and returns `Response[BatchResult]` (typed `results`, `BatchItemResult.Decode`/`Err`); `Quota.Estimate` takes a `QuotaEstimateRequest`.
- Generated types: `map[string]any` replaced where the contract gives a value type (`Compare` series values `map[string]float64`, big-trade `percentiles` and broker-inventory `series` `map[string]int64`, technical `ema`/`sma` `map[string]*float64`); profile `labels` and quote `notations` are `[]string`; volume-profile `lvn` is `[]int64`.
- The default `http.Client` no longer has a 30s whole-call `Timeout`; see `WithTimeout`.

New:

- `WithTimeout(d)`: per-attempt timeout (default 30s, 0 disables), also applied on top of `WithHTTPClient`.
- `GET /brokers/top` (broker teraktif: largest buy + sell value over the last 1, 5 or 20 exchange days; `type` all/foreign/domestic, `limit` up to 20) as `Brokers.Top`. 70 operations.
- Package doc: dates and timestamps stay strings permanently (`YYYY-MM-DD` in WIB, ISO 8601).
- Tests: `TestVersion` checks CHANGELOG and (on tag builds) the git tag against `Version`; release.yml fails if the tag is not `v`+`Version`. CI builds `examples/`.

## 0.2.5 — 2026-12-08

- New `GET /brokers/top` (most active brokers).

## 0.2.4 — 2026-12-04

- `Idempotency-Key` is sent on every request and reused across retries.
- Regenerated from the final spec (`idempotency_key_used`, picks for Prime, book events).

## 0.2.3 — 2026-12-04

- Fix: the server signals "data is being prepared" with HTTP 503 and error code `preparing`. This now maps to `ErrDataPreparing` (still retried like any 503; no longer matches `ErrServer`); the legacy HTTP 202 `data_preparing` is still accepted.
- Spec: `spec/asyncapi.json` synced (picks 1 Kredit per minute; bookevents without initial data or resume; resume only on `trades`; `delta_pct`/`vwap` are numbers).
- README: retry note and WebSocket rates updated.

## 0.2.1 — 2026-12-03

Synced with the current PTB Public API contract (69 operations).

- New: `GET /brokers/foreign` (Foreign Broker list) as `Brokers.Foreign`.
- New: `date` parameter on `Stocks.Orderbook`.
- Breaking: parameters the server never supported have been removed (the server ignored them):
  - `format` on every endpoint (the API returns JSON only; no CSV).
  - `use_net` on `Brokers.Stalker`; `from`/`to`/`metrics` on `compare`; `since` on `Indices.IHSGFlow`;
    `from`/`to`/`sort` on `Market.ForeignFlowStocks`; `board` on `Market.MostActive` and `Stocks.Trades`;
    `date`/`only_conversions` on `Market.Scripless`; `days`/`month` on `Picks.Stats`; `group_by` on
    `Stocks.BrokersSummary`; `from`/`to`/`sort`/`order` on `Stocks.CorporateActions`; `big`/`days` on
    `Stocks.Orderflow`; `include` on `Stocks.Profile`; `view` on `Stocks.Scripless`; `indicators` on
    `Stocks.Technical`; `days`/`mode`/`tick` on `Stocks.VolumeProfile`.
  - `limit`/`cursor` on `Stocks.Heatmap` (REST heatmap serves finished sessions only, in one response).
- Breaking: enums narrowed to what the server accepts: `Stocks.Ohlcv` interval `1d` only; `Indices.Get` interval
  `1d` or `1m`; `board` is `RG`, `NG` or `TN` (no `ALL`) on `Market.Eod` and `Stocks.Ohlcv`; `Indices.IHSGFlow`
  step 60 to 3600 seconds.
- Default `order` is `desc` on every endpoint except `Market.Eod` (`asc`).
- Response shapes follow the contract: several list endpoints (reference, indices, radar, rankings, most-active)
  now return arrays; `Market.Bubbles`, `Market.NetFlow`, `Indices.IHSGFlow`, `Stocks.BigTrades`,
  `Stocks.VolumeProfile` and `Brokers.Stalker` return one object, so their `...Iter` methods were removed
  (as were the iterators for `Stocks.Heatmap` and `Stocks.Scripless`);
  `Reference.Stocks` gained `StocksIter`.
- Generator: response fields the contract types as `integer` but documents as decimals (`change_pct` on OHLCV,
  most-active and pre-market auction, `delta_pct`/`vwap` on order flow and big trades, `pct_outstanding`, sector
  `pressure`) are typed as floating-point numbers, so real responses decode correctly.
- WebSocket: automatic resume after reconnect is sent only for `trades`, the only channel the server can resume
  (it answered `invalid_resume` for the others). Other channels are re-subscribed and continue from live data.
  `Stream.Resume` on another channel returns `ErrNotResumable`.
- Fix: `Batch` now fills `Data` with `status` and `results` (the batch response has no `data` envelope, so `Data` was always nil).
- Docs: today's trade data is billed 5 credits per 1,000 unpaid trades (min 5 per request), shared per
  account + symbol + day; resume costs 5 credits per 1,000 resent trades; CSV mention removed.

## 0.2.0 — 2026-12-02

Synced with the current PTB Public API contract (68 operations).

- Breaking: removed `Market.ExtremeResults`, `Brokers.Inventory`, `Screeners.Broker`. The API never served them (404); they are not part of the public API.
- New `Board` parameter on market and per-stock foreign flow: `RG` (default), `NG` or `ALL` (RG + NG, matches the web's daily net).
  Broker endpoints accept `board=RG` only and report `meta.board`.
- `market.foreign-flow` now documents `today`/`weekly`/`monthly`/`period` objects with `net_regular` and `net_nego`.
- Updated response fields for `account.usage`, `market.flow`, `market.action`, `market.premarket-auction`,
  `market.scripless/top` (limit max 100) and `indices.activity`; contract updates for `market.bubbles` (`date`),
  `market.net-flow` and `stocks.book-events`.

## 0.1.1

- Docs: build with a current Go release; stdlib fixes (net/http, crypto/x509) come from your toolchain, not this module.
- Repo: Dependabot, protected `main` and release tags.

## 0.1.0 — 2026-11-28

- First version, generated from the PTB Public API contract (OpenAPI 1.0.0, AsyncAPI 1.0.0).
- Typed client for all 71 `/v1` operations, cursor paging iterators, retries with backoff honouring `Retry-After`,
  automatic `Idempotency-Key` for POST, billing block and credit headers, typed errors for the error catalog.
- WebSocket client for `/v1/stream` with subscribe/unsubscribe/resume and automatic reconnect.
