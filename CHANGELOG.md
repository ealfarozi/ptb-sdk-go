# Changelog

## Unreleased

- New: `GET /brokers/top` (broker teraktif: largest buy + sell value over the last 1, 5 or 20 exchange days; `type` all/foreign/domestic, `limit` up to 20) as `Brokers.Top`. 70 operations.

## 0.2.3 — 2026-12-04

- Fix: the server signals "data is being prepared" with HTTP 503 and error code `preparing`. This now maps to `ErrDataPreparing` (still retried like any 503; no longer matches `ErrServer`); the legacy HTTP 202 `data_preparing` is still accepted.
- Spec: `spec/asyncapi.json` synced (picks 1 Kredit per minute; bookevents without initial data or resume; resume only on `trades`; `delta_pct`/`vwap` are numbers).
- README: retry note and WebSocket rates updated.

## 0.2.1 — 2026-12-03

Synced with the current PTB Public API contract (69 operations).

- New: `GET /brokers/foreign` (foreign broker list) as `Brokers.Foreign`.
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
