# Changelog

## 0.1.1

- Docs: build with a current Go release; stdlib fixes (net/http, crypto/x509) come from your toolchain, not this module.
- Repo: Dependabot, protected `main` and release tags.

## 0.1.0 (unreleased)

- First version, generated from the PTB Public API contract (OpenAPI 1.0.0, AsyncAPI 1.0.0).
- Typed client for all 71 `/v1` operations, cursor paging iterators, retries with backoff honouring `Retry-After`,
  automatic `Idempotency-Key` for POST, billing block and credit headers, typed errors for the error catalog.
- WebSocket client for `/v1/stream` with subscribe/unsubscribe/resume and automatic reconnect.
