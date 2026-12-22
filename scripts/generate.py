#!/usr/bin/env python3
"""Generate typed endpoint code for the PTB SDKs from spec/openapi.json.

Usage: python3 scripts/generate.py --lang {python,ts,go} --spec spec/openapi.json --out <file>

The same script lives in all three SDK repositories. CI regenerates the
endpoint file and fails if it differs from the committed one.
"""

from __future__ import annotations

import argparse
import json
import keyword
import re
from collections import OrderedDict

SKIP_PARAMS = {"format", "Idempotency-Key"}  # format=csv goes through raw(); idempotency is automatic
ROOT_NAMESPACES = {"compare", "batch"}
NAME_OVERRIDES = {
    "getIndices": "list",
    # Member features (/me): writes get a verb so they do not clash with the GET of the same path.
    "postMeWatchlist": "update_watchlist",
    "postMeAlerts": "create_alert",
    "patchMeAlertsId": "update_alert",
    "deleteMeAlertsId": "delete_alert",
    "postMeNotificationsRead": "mark_notifications_read",
    "postMeEpisodes": "create_episode",
    "postMeEpisodesIdReveal": "reveal_episode",
    "postMeJournalPath": "create_journal",
    "putMeJournalPath": "update_journal",
    "deleteMeJournalPath": "delete_journal",
}
# Path parameters that may contain "/" (e.g. journal "theses/<id>"). The SDK validates them
# (safe characters only, no "." / ".." segments) and sends them without escaping "/".
WILDCARD_PARAMS = {("/me/journal/{path}", "path")}


def snake(s: str) -> str:
    s = s.replace("-", "_")
    s = re.sub(r"([a-z0-9])([A-Z])", r"\1_\2", s)
    return s.lower()


def pascal(s: str) -> str:
    return "".join(p[:1].upper() + p[1:] for p in re.split(r"[_\-\s/{}]+", snake(s)) if p)


def camel(s: str) -> str:
    p = pascal(s)
    return p[:1].lower() + p[1:]


GO_INITIALISMS = {
    "id": "ID",
    "url": "URL",
    "ihsg": "IHSG",
    "ptb": "PTB",
    "etag": "ETag",
    "api": "API",
    "vwap": "VWAP",
    "poc": "POC",
    "cvd": "CVD",
    "rsi": "RSI",
    "macd": "MACD",
    "sma": "SMA",
    "ema": "EMA",
    "eod": "EOD",
    "pct": "Pct",
}


def go_name(s: str) -> str:
    parts = [p for p in re.split(r"[_\-\s/{}]+", snake(s)) if p]
    out = "".join(GO_INITIALISMS.get(p, p[:1].upper() + p[1:]) for p in parts)
    if out and out[0].isdigit():
        out = "N" + out
    return out


class Op:
    def __init__(self, path, method, o):
        self.path, self.method, self.raw = path, method.upper(), o
        self.op_id = o["operationId"]
        self.summary = (o.get("summary") or "").strip()
        self.description = (o.get("description") or "").strip()
        self.params = [p for p in o.get("parameters", []) if p["name"] not in SKIP_PARAMS]
        self.path_params = [p for p in self.params if p["in"] == "path"]
        self.query_params = [p for p in self.params if p["in"] == "query"]
        # Writes always take a JSON body (the spec does not always declare one for PUT/PATCH).
        self.has_body = "requestBody" in o or self.method in ("POST", "PUT", "PATCH")
        self.wildcards = {p["name"] for p in self.path_params if (path, p["name"]) in WILDCARD_PARAMS}
        self.paged = any(p["name"] == "cursor" for p in self.query_params)
        data = o["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["data"]
        self.data_schema = data
        segs = [s for s in path.strip("/").split("/")]
        lit = [s for s in segs if not s.startswith("{")]
        if lit[0] in ROOT_NAMESPACES:
            self.namespace, rest = None, lit
        else:
            self.namespace, rest = lit[0], lit[1:]
        if self.op_id in NAME_OVERRIDES:
            self.name = NAME_OVERRIDES[self.op_id]
        elif rest:
            self.name = snake("_".join(rest))
        else:
            self.name = "get"
        if self.method == "POST" and self.namespace is None and self.name == "batch":
            self.name = "batch"
        self.type_base = pascal(
            self.op_id[3:] if self.op_id.startswith("get") else self.op_id[4:] if self.op_id.startswith("post") else self.op_id
        )
        self.row_schema = data.get("items") if self.paged and data.get("type") == "array" else None


def load_ops(spec):
    ops = []
    for path, v in spec["paths"].items():
        for m, o in v.items():
            if m in ("get", "post", "put", "delete", "patch"):
                ops.append(Op(path, m, o))
    # A write whose type name clashes with another operation's (GET and POST of one path) keeps
    # its full operationId as type name.
    bases = {}
    for op in ops:
        bases.setdefault(op.type_base, []).append(op)
    for group in bases.values():
        if len(group) > 1:
            for op in group:
                if op.method != "GET":
                    op.type_base = pascal(op.op_id)
    seen = set()
    for op in ops:
        k = (op.namespace, op.name)
        assert k not in seen, f"duplicate method name {k}"
        seen.add(k)
    return ops


# Some contract fields are typed "integer" although the server sends decimals (percentages,
# VWAP, fractions; their description says so). Typing them as integers would make strict
# decoders (Go's encoding/json) fail on real responses, so they are widened to "number".
_DECIMAL_HINT = re.compile(r"desimal|decimal|pecahan|\(%|%\)", re.I)


def schema_types(s):
    t = s.get("type")
    if t is None:
        return [], False
    if isinstance(t, list):
        ts, nullable = [x for x in t if x != "null"], "null" in t
    else:
        ts, nullable = [t], bool(s.get("nullable"))
    if ts == ["integer"] and _DECIMAL_HINT.search(s.get("description") or ""):
        ts = ["number"]
    return ts, nullable


def doc_line(s):
    return " ".join((s or "").split())


# ---------------------------------------------------------------- Python


# Request bodies the spec only types as "object" (and the /batch result, which has no "data"
# envelope). Shapes follow the examples in spec/openapi.json and docs/public-api/catalog.md.
PY_BODY_TYPES = {
    "postBatch": ("BatchRequest", "BatchData"),
    "postQuotaEstimate": ("QuotaEstimateRequest", None),
}

PY_STATIC_TYPES = '''

class RequestItem(TypedDict, total=False):
    """One sub-request of ``batch`` / ``quota.estimate``."""

    id: str  # your own label, echoed back in the result
    path: Required[str]  # endpoint path without /v1, e.g. "/stocks/BBCA/quote"
    params: Dict[str, Any]  # query parameters of that endpoint


class QuotaEstimateRequest(TypedDict):
    items: List[RequestItem]


class BatchRequest(TypedDict, total=False):
    items: Required[List[RequestItem]]
    max_credits: int  # refuse the batch if the estimated maximum exceeds this


class BatchItemError(TypedDict, total=False):
    code: str
    message: str
    docs_url: str


class BatchResult(TypedDict, total=False):
    """One item of ``BatchData.results``; ``data`` has the shape of the endpoint called."""

    id: str
    status: int  # HTTP status of this item
    credits_charged: int
    data: Any
    meta: Dict[str, Any]
    error: BatchItemError


class BatchData(TypedDict, total=False):
    """``POST /batch`` answers without a ``data`` envelope; the SDK exposes the rest here."""

    status: int
    results: List[BatchResult]
'''


def py_emit(spec):
    ops = load_ops(spec)
    defs = OrderedDict()

    def py_type(s, name):
        ts, nullable = schema_types(s)
        if not ts:
            base = "Any"
        elif len(ts) > 1:
            base = "Any"
        else:
            t = ts[0]
            if t == "object" and s.get("properties"):
                base = py_typed_dict(s, name)
            elif t == "object":
                base = "Dict[str, Any]"
            elif t == "array":
                base = f"List[{py_type(s.get('items') or {}, name + 'Item')}]"
            else:
                base = {"string": "str", "integer": "int", "number": "float", "boolean": "bool"}.get(t, "Any")
        return f"Optional[{base}]" if nullable else base

    def py_typed_dict(s, name):
        if name in defs:
            return name
        defs[name] = None
        fields = []
        for k, v in s["properties"].items():
            fields.append((k, py_type(v, name + pascal(k)), doc_line(v.get("description"))))
        defs[name] = fields
        return name

    def ptype(p):
        s = p["schema"]
        if "enum" in s:
            return "Literal[" + ", ".join(json.dumps(e) for e in s["enum"]) + "]"
        ts, _ = schema_types(s)
        return {"string": "str", "integer": "int", "number": "float", "boolean": "bool"}.get(ts[0] if ts else "", "Any")

    def pyarg(n):
        n = snake(n)
        return n + "_" if keyword.iskeyword(n) else n

    out = [
        "# Code generated by scripts/generate.py from spec/openapi.json. DO NOT EDIT.",
        "from __future__ import annotations",
        "",
        "import sys",
        "from typing import TYPE_CHECKING, Any, AsyncIterator, Dict, Iterator, List, Optional",
        "",
        "if sys.version_info >= (3, 11):",
        "    from typing import Literal, Required, TypedDict",
        "else:  # pragma: no cover",
        "    from typing_extensions import Literal, Required, TypedDict",
        "",
        "from ._paths import _wildcard_path",
        "from ._response import Response",
        "",
        "if TYPE_CHECKING:  # pragma: no cover",
        "    from ._client import AsyncTransport, SyncTransport",
        "",
    ]
    for op in ops:
        body_t, data_t = PY_BODY_TYPES.get(op.op_id, (None, None))
        op.py_body = body_t or "Dict[str, Any]"
        op.py_data = data_t or py_type(op.data_schema, op.type_base + "Data")
        op.py_row = py_type(op.row_schema, op.type_base + "DataItem") if op.row_schema else None
    body = []
    for name, fields in defs.items():
        body.append(f"\nclass {name}(TypedDict, total=False):")
        if not fields:
            body.append("    pass")
        for k, t, d in fields:
            if not k.isidentifier() or keyword.iskeyword(k):
                continue
            body.append(f"    {k}: {t}" + (f"  # {d}" if d and d != k else ""))
    out += body
    out.append(PY_STATIC_TYPES.rstrip("\n"))
    out.append("")

    namespaces = OrderedDict()
    for op in ops:
        namespaces.setdefault(op.namespace, []).append(op)

    def method_sig(op, is_async):
        args = ["self"]
        for p in op.path_params:
            args.append(f"{pyarg(p['name'])}: str")
        if op.has_body:
            args.append(f"body: {op.py_body}")
        kw = [f"{pyarg(p['name'])}: {ptype(p)}" for p in op.query_params if p.get("required")]
        for p in op.query_params:
            if p["name"] == "cursor" or p.get("required"):
                continue
            kw.append(f"{pyarg(p['name'])}: Optional[{ptype(p)}] = None")
        if op.paged:
            kw.append("cursor: Optional[str] = None")
        kw.append("if_none_match: Optional[str] = None")
        if op.method != "GET":
            kw.append("idempotency_key: Optional[str] = None")
        return args + ["*"] + kw

    def call_body(op, transport_call, extra_ret=""):
        lines = []
        path = op.path
        for p in op.path_params:
            a = pyarg(p["name"])
            path = path.replace("{" + p["name"] + "}", "{_wildcard_path(" + a + ")}" if p["name"] in op.wildcards else "{" + a + "}")
        fpath = "f" + json.dumps(path) if op.path_params else json.dumps(path)
        q = ", ".join(f"{json.dumps(p['name'])}: {pyarg(p['name'])}" for p in op.query_params)
        lines.append(f"        params: Dict[str, Any] = {{{q}}}")
        args = [json.dumps(op.method), fpath, "params"]
        if op.has_body:
            args.append("body=body")
        if op.method != "GET":
            args.append("idempotency_key=idempotency_key")
        args.append("if_none_match=if_none_match")
        lines.append(f"        return {transport_call}({', '.join(args)})")
        return lines

    def iter_method(op, is_async):
        qa = [p for p in op.query_params if p["name"] != "cursor"]
        args = ["self"] + [f"{pyarg(p['name'])}: str" for p in op.path_params] + ["*"]
        args += [f"{pyarg(p['name'])}: {ptype(p)}" for p in qa if p.get("required")]
        args += [f"{pyarg(p['name'])}: Optional[{ptype(p)}] = None" for p in qa if not p.get("required")]
        path = op.path
        for p in op.path_params:
            path = path.replace("{" + p["name"] + "}", "{" + pyarg(p["name"]) + "}")
        fpath = "f" + json.dumps(path) if op.path_params else json.dumps(path)
        q = ", ".join(f"{json.dumps(p['name'])}: {pyarg(p['name'])}" for p in qa)
        ret = f"AsyncIterator[{op.py_row}]" if is_async else f"Iterator[{op.py_row}]"
        pre = "async " if is_async else ""
        l = [
            f"    {pre}def {op.name}_iter({', '.join(args)}) -> {ret}:",
            f'        """Iterate every row of :meth:`{op.name}` across all pages (1 Kredit per page)."""',
            f"        params: Dict[str, Any] = {{{q}}}",
        ]
        if is_async:
            l += [f"        async for row in self._t.paginate({fpath}, params):", "            yield row"]
        else:
            l += [f"        yield from self._t.paginate({fpath}, params)"]
        return l

    for is_async in (False, True):
        prefix = "Async" if is_async else ""
        tname = "AsyncTransport" if is_async else "SyncTransport"
        for ns, nops in namespaces.items():
            cls = f"{prefix}{pascal(ns)}API" if ns else f"{prefix}RootAPI"
            out.append(f"\nclass {cls}:")
            out.append(f'    """Endpoints under ``/{ns}``."""' if ns else '    """Top-level endpoints."""')
            out.append("")
            out.append(f"    def __init__(self, transport: {tname}) -> None:")
            out.append("        self._t = transport")
            for op in nops:
                out.append("")
                pre = "async " if is_async else ""
                out.append(f"    {pre}def {op.name}({', '.join(method_sig(op, is_async))}) -> Response[{op.py_data}]:")
                doc = f"{op.method} {op.path} — {op.summary}"
                out.append(f'        """{doc}')
                if op.description:
                    out.append("")
                    for ln in op.description.splitlines():
                        out.append(("        " + ln.replace('"""', "'''").replace("\\", "\\\\")).rstrip())
                out.append('        """')
                call = "await self._t.request" if is_async else "self._t.request"
                out += call_body(op, call)
                if op.paged and op.py_row:
                    out.append("")
                    out += iter_method(op, is_async)
            out.append("")
    # aggregate mixin
    for is_async in (False, True):
        prefix = "Async" if is_async else ""
        tname = "AsyncTransport" if is_async else "SyncTransport"
        out.append(f"\nclass _{prefix}Endpoints:")
        out.append(f"    def _init_endpoints(self, transport: {tname}) -> None:")
        for ns in namespaces:
            if ns:
                out.append(f"        self.{snake(ns)} = {prefix}{pascal(ns)}API(transport)")
        out.append(f"        self._root = {prefix}RootAPI(transport)")
        for op in namespaces.get(None, []):
            out.append(f"        self.{op.name} = self._root.{op.name}")
        out.append("")
    ops_map = ", ".join(
        json.dumps(f"{op.method} {op.path}") + ": " + json.dumps((op.namespace + "." if op.namespace else "") + op.name) for op in ops
    )
    out.append("\n#: Every REST operation -> SDK method (``namespace.method``). Private; used by tests and tooling.")
    out.append(f"_OPERATIONS: Dict[str, str] = {{{ops_map}}}")
    return "\n".join(out) + "\n"


# ---------------------------------------------------------------- TypeScript


# The spec types the /batch and /quota/estimate request bodies (and the /batch response, which has no
# "data" envelope) as a bare object. Their shapes come from the backend handler (internal/publicapi/batch.go)
# and docs/public-api/catalog.md, so the TS SDK declares them here.
TS_SDK_TYPES = """/** One sub-request of `batch()` / `quota.estimate()`. */
export interface BatchItemRequest {
  /** Unique within the request, max 64 characters. Echoed back in the result. */
  id: string;
  /** Endpoint path without `/v1` and without a query string, e.g. `/stocks/BBCA/quote`. */
  path: string;
  /** Query parameters. The server accepts string values only. */
  params?: Record<string, string>;
}

/** Body of `quota.estimate()` (max 50 items). */
export interface QuotaEstimateBody {
  items: BatchItemRequest[];
}

/** Body of `batch()`. Item limit depends on the plan (Starter 10, Builder 25, Scale 50, Business and Enterprise 100). */
export interface BatchBody {
  items: BatchItemRequest[];
  /** Reject the whole batch (HTTP 402 `max_credits_exceeded`) when the estimated cost is higher. */
  max_credits?: number;
}

/** One item of the `batch()` response, in request order. */
export interface BatchResult {
  id: string;
  /** HTTP status of the sub-request. */
  status: number;
  /** Credits charged for this item (0 when it failed). */
  credits_charged?: number;
  /** Present when `status` < 300; same shape as the endpoint's own `data`. */
  data?: unknown;
  meta?: Meta;
  /** Present when the item failed. */
  error?: { code?: string; message?: string; docs_url?: string };
}

/** `r.data` of `batch()`: the batch response has no `data` envelope, so the SDK exposes `status` + `results`. */
export interface BatchData {
  /** COMPLETE (all items OK), PARTIAL (some failed) or FAILED (all failed). */
  status?: "COMPLETE" | "PARTIAL" | "FAILED";
  results?: BatchResult[];
}
"""
_COMMA_LIST = re.compile(r"dipisah koma|comma.separated", re.I)
TS_BODY_TYPES = {"/batch": "BatchBody", "/quota/estimate": "QuotaEstimateBody"}
TS_DATA_TYPES = {"/batch": "BatchData"}


def ts_emit(spec):
    ops = load_ops(spec)
    defs = OrderedDict()

    def ts_type(s, name):
        ts, nullable = schema_types(s)
        if not ts or len(ts) > 1:
            base = "unknown"
        else:
            t = ts[0]
            if t == "object" and s.get("properties"):
                base = ts_iface(s, name)
            elif t == "object":
                base = "Record<string, unknown>"
            elif t == "array":
                base = f"Array<{ts_type(s.get('items') or {}, name + 'Item')}>"
            else:
                base = {"string": "string", "integer": "number", "number": "number", "boolean": "boolean"}.get(t, "unknown")
        return f"{base} | null" if nullable else base

    def ts_iface(s, name):
        if name in defs:
            return name
        defs[name] = None
        defs[name] = [(k, ts_type(v, name + pascal(k)), doc_line(v.get("description"))) for k, v in s["properties"].items()]
        return name

    def ptype(p):
        s = p["schema"]
        if "enum" in s:
            return " | ".join(json.dumps(e) for e in s["enum"])
        ts, _ = schema_types(s)
        if ts == ["string"] and _COMMA_LIST.search(p.get("description") or ""):
            return "string | string[]"  # arrays are joined with "," by the transport
        return {"string": "string", "integer": "number", "number": "number", "boolean": "boolean"}.get(ts[0] if ts else "", "unknown")

    for op in ops:
        op.ts_data = TS_DATA_TYPES.get(op.path) or ts_type(op.data_schema, op.type_base + "Data")
        op.ts_row = ts_type(op.row_schema, op.type_base + "DataItem") if op.row_schema else None

    out = [
        "// Code generated by scripts/generate.py from spec/openapi.json. DO NOT EDIT.",
        "/* eslint-disable */",
        'import { wildcardPath } from "./paths.js";',
        'import type { Transport, RequestOptions } from "./transport.js";',
        'import type { Meta, PTBResponse } from "./response.js";',
        "",
        TS_SDK_TYPES,
    ]
    for name, fields in defs.items():
        out.append(f"export interface {name} {{")
        for k, t, d in fields:
            key = k if re.match(r"^[A-Za-z_$][\w$]*$", k) else json.dumps(k)
            if d and d != k:
                out.append(f"  /** {d.replace('*/', '* /')} */")
            out.append(f"  {key}?: {t};")
        out.append("}\n")
    namespaces = OrderedDict()
    for op in ops:
        namespaces.setdefault(op.namespace, []).append(op)
    for op in ops:
        out.append(f"export interface {op.type_base}Params {{")
        for p in op.query_params:
            d = doc_line(p.get("description"))
            if d and d != p["name"]:
                out.append(f"  /** {d.replace('*/', '* /')} */")
            out.append(f"  {p['name']}{'' if p.get('required') else '?'}: {ptype(p)};")
        out.append("}\n")

    def path_expr(op):
        path = op.path
        for p in op.path_params:
            fn = "wildcardPath" if p["name"] in op.wildcards else "encodeURIComponent"
            path = path.replace("{" + p["name"] + "}", "${" + fn + "(" + camel(p["name"]) + ")}")
        return "`" + path + "`"

    for ns, nops in namespaces.items():
        cls = f"{pascal(ns)}API" if ns else "RootAPI"
        out.append(f"/** Endpoints under `/{ns}`. */" if ns else "/** Top-level endpoints. */")
        out.append(f"export class {cls} {{")
        out.append("  constructor(private readonly t: Transport) {}")
        for op in nops:
            mname = camel(op.name)
            pargs = [f"{camel(p['name'])}: string" for p in op.path_params]
            if op.has_body:
                pargs.append(f"body: {TS_BODY_TYPES.get(op.path, 'Record<string, unknown>')}")
            req = any(p.get("required") for p in op.query_params)
            pdef = f"params: {op.type_base}Params" if req else f"params: {op.type_base}Params = {{}}"
            sig = ", ".join(pargs + [pdef, "options: RequestOptions = {}"])
            out.append("")
            out.append(f"  /**\n   * {op.method} {op.path} — {op.summary.replace('*/', '* /')}")
            if op.description:
                out.append("   *")
                for ln in op.description.splitlines():
                    out.append(("   * " + ln.replace("*/", "* /")).rstrip())
            out.append("   */")
            out.append(f"  {mname}({sig}): Promise<PTBResponse<{op.ts_data}>> {{")
            body = ", body" if op.has_body else ", undefined"
            out.append(
                f"    return this.t.request<{op.ts_data}>({json.dumps(op.method)}, {path_expr(op)}, params as unknown as Record<string, unknown>{body}, options);"
            )
            out.append("  }")
            if op.paged and op.ts_row:
                psig = ", ".join(
                    [f"{camel(p['name'])}: string" for p in op.path_params]
                    + [f'params: Omit<{op.type_base}Params, "cursor"> = {{}}', "options: RequestOptions = {}"]
                )
                out.append("")
                out.append(f"  /** Iterate every row of `{mname}` across all pages (1 Kredit per page). */")
                out.append(f"  {mname}Iter({psig}): AsyncGenerator<{op.ts_row}> {{")
                out.append(
                    f"    return this.t.paginate<{op.ts_row}>({path_expr(op)}, params as unknown as Record<string, unknown>, options);"
                )
                out.append("  }")
        out.append("}\n")
    out.append("export interface Endpoints {")
    for ns in namespaces:
        if ns:
            out.append(f"  readonly {camel(ns)}: {pascal(ns)}API;")
    out.append("}\n")
    out.append("/** @internal */")
    out.append("export function buildEndpoints(t: Transport) {")
    out.append("  const root = new RootAPI(t);")
    out.append("  return {")
    for ns in namespaces:
        if ns:
            out.append(f"    {camel(ns)}: new {pascal(ns)}API(t),")
    for op in namespaces.get(None, []):
        out.append(f"    {camel(op.name)}: root.{camel(op.name)}.bind(root),")
    out.append("  };\n}\n")
    out.append("/** @internal Every REST operation -> SDK method (`namespace.method`). */")
    out.append("export const OPERATIONS: Record<string, string> = {")
    for op in ops:
        out.append(
            f"  {json.dumps(op.method + ' ' + op.path)}: {json.dumps((camel(op.namespace) + '.' if op.namespace else '') + camel(op.name))},"
        )
    out.append("};")
    return "\n".join(out) + "\n"


# ---------------------------------------------------------------- Go


# Go request bodies and responses the spec leaves untyped ("type": "object"); the types are
# hand-written in batch.go from the backend handler (internal/publicapi/batch.go).
GO_BODY_TYPES = {"postBatch": "BatchRequest", "postQuotaEstimate": "QuotaEstimateRequest"}
GO_DATA_TYPES = {"postBatch": "BatchResult"}
# Fields whose contract schema is malformed, typed from the documented example (keyed by Go type path).
GO_FIELD_TYPES = {"StocksSymbolQuoteDataNotations": "[]string"}  # items {"type": "array"}; example ["E"]


def go_emit(spec):
    ops = load_ops(spec)
    defs = OrderedDict()

    def go_type(s, name):
        ts, nullable = schema_types(s)
        if len(ts) == 1 and ts[0] == "array" and nullable and not s.get("items"):
            return "[]any"  # a nil slice already represents null
        if len(ts) == 1 and ts[0].startswith("array of "):
            return "[]" + go_type({"type": ts[0][len("array of ") :]}, name + "Item")  # e.g. "array of string"; nil = null
        if not ts or len(ts) > 1:
            return "any"
        t = ts[0]
        if t == "object" and s.get("properties"):
            base = go_struct(s, name)
            return "*" + base if nullable else base
        if t == "object":
            ap = s.get("additionalProperties")
            if isinstance(ap, dict) and ap.get("type"):
                vt = go_type(ap, name + "Value")
                # Values documented as possibly null (e.g. EMA for a period longer than the data).
                if re.search(r"\bnull\b", ap.get("description") or "") and vt in ("int64", "float64", "string", "bool"):
                    vt = "*" + vt
                return "map[string]" + vt
            return "map[string]any"
        if name in GO_FIELD_TYPES:
            return GO_FIELD_TYPES[name]
        if t == "array":
            items = s.get("items") or {}
            it = items.get("type")
            if isinstance(it, str) and it.startswith("array of "):
                # Contract quirk: items spelled "array of integer" mean integer items (lvn is []int64 in the backend).
                items = {**items, "type": it[len("array of ") :]}
            return "[]" + go_type(items, name + "Item")
        base = {"string": "string", "integer": "int64", "number": "float64", "boolean": "bool"}.get(t, "any")
        return ("*" + base) if nullable and base != "any" else base

    def go_struct(s, name):
        if name in defs:
            return name
        defs[name] = None
        fields = []
        used = set()
        for k, v in s["properties"].items():
            fn = go_name(k) or "X"
            while fn in used:
                fn += "_"
            used.add(fn)
            fields.append((fn, go_type(v, name + go_name(k)), k, doc_line(v.get("description"))))
        defs[name] = fields
        return name

    def gptype(p):
        ts, _ = schema_types(p["schema"])
        return {"string": "string", "integer": "*int64", "number": "*float64", "boolean": "*bool"}.get(ts[0] if ts else "", "string")

    for op in ops:
        op.go_base = go_name(op.type_base)
        op.go_data = GO_DATA_TYPES.get(op.op_id) or go_type(op.data_schema, op.go_base + "Data")
        op.go_row = go_type(op.row_schema, op.go_base + "DataItem") if op.row_schema else None

    out = [
        "// Code generated by scripts/generate.py from spec/openapi.json. DO NOT EDIT.",
        "",
        "package ptb",
        "",
        "import (",
        '\t"context"',
        '\t"iter"',
        '\t"net/url"',
        ")",
        "",
    ]
    for name, fields in defs.items():
        out.append(f"// {name} is generated from the OpenAPI schema.")
        out.append(f"type {name} struct {{")
        for fn, t, k, d in fields:
            cmt = f" // {d}" if d and d != k else ""
            out.append(f'\t{fn} {t} `json:"{k},omitempty"`{cmt}')
        out.append("}\n")
    for op in ops:
        out.append(f"// {op.go_base}Params are the query parameters of {op.method} {op.path}.")
        out.append(f"type {op.go_base}Params struct {{")
        for p in op.query_params:
            d = doc_line(p.get("description"))
            enum = p["schema"].get("enum")
            if enum:
                d = (d + " " if d and d != p["name"] else "") + "(" + "|".join(str(e) for e in enum) + ")"
            if p.get("required"):
                d = "Required. " + (d if d != p["name"] else "")
            cmt = f" // {d}" if d and d != p["name"] else ""
            out.append(f'\t{go_name(p["name"])} {gptype(p)} `query:"{p["name"]}"`{cmt}')
        out.append("}\n")
        out.append(f"func (p *{op.go_base}Params) values() url.Values {{")
        out.append("\tv := url.Values{}")
        out.append("\tif p == nil {\n\t\treturn v\n\t}")
        for p in op.query_params:
            fn = go_name(p["name"])
            gt = gptype(p)
            if gt == "string":
                out.append(f'\tsetString(v, "{p["name"]}", p.{fn})')
            elif gt == "*int64":
                out.append(f'\tsetInt(v, "{p["name"]}", p.{fn})')
            elif gt == "*float64":
                out.append(f'\tsetFloat(v, "{p["name"]}", p.{fn})')
            else:
                out.append(f'\tsetBool(v, "{p["name"]}", p.{fn})')
        out.append("\treturn v\n}\n")
    namespaces = OrderedDict()
    for op in ops:
        namespaces.setdefault(op.namespace, []).append(op)

    def path_expr(op):
        if not op.path_params:
            return json.dumps(op.path)
        parts = re.split(r"(\{[^}]+\})", op.path)
        exprs = []
        for part in parts:
            if not part:
                continue
            if part.startswith("{") and part[1:-1] in op.wildcards:
                exprs.append(camel(part[1:-1]) + "Seg")
            elif part.startswith("{"):
                exprs.append(f"url.PathEscape({camel(part[1:-1])})")
            else:
                exprs.append(json.dumps(part))
        return " + ".join(exprs)

    for ns, nops in namespaces.items():
        svc = f"{go_name(ns)}Service" if ns else "rootService"
        if ns:
            out.append(f"// {svc} groups the endpoints under /{ns}.")
            out.append(f"type {svc} struct{{ c *Client }}\n")
        for op in nops:
            mname = go_name(op.name)
            recv = f"(s *{svc})" if ns else "(c *Client)"
            cl = "s.c" if ns else "c"
            if not ns:
                mname = go_name(op.name)
            args = ["ctx context.Context"] + [f"{camel(p['name'])} string" for p in op.path_params]
            if op.has_body:
                args.append(f"body {GO_BODY_TYPES.get(op.op_id, 'any')}")
            args.append(f"params *{op.go_base}Params")
            args.append("opts ...RequestOption")
            out.append(f"// {mname} calls {op.method} {op.path} — {op.summary}")
            if op.description:
                out.append("//")
                for ln in op.description.splitlines():
                    out.append(("// " + ln).rstrip())
            out.append(f"func {recv} {mname}({', '.join(args)}) (*Response[{op.go_data}], error) {{")
            body = "body" if op.has_body else "nil"
            for w in sorted(op.wildcards):
                out.append(f"\t{camel(w)}Seg, err := wildcardPath({camel(w)})")
                out.append("\tif err != nil {\n\t\treturn nil, err\n\t}")
            out.append(f"\treturn do[{op.go_data}]({cl}, ctx, {json.dumps(op.method)}, {path_expr(op)}, params.values(), {body}, opts...)")
            out.append("}\n")
            if op.paged and op.go_row:
                pargs = (
                    ["ctx context.Context"]
                    + [f"{camel(p['name'])} string" for p in op.path_params]
                    + [f"params *{op.go_base}Params", "opts ...RequestOption"]
                )
                out.append(f"// {mname}Iter iterates every row of {mname} across all pages (1 Kredit per page).")
                out.append(f"func {recv} {mname}Iter({', '.join(pargs)}) iter.Seq2[{op.go_row}, error] {{")
                out.append(f"\treturn paginate[{op.go_row}]({cl}, ctx, {path_expr(op)}, params.values(), opts...)")
                out.append("}\n")
    out.append("type services struct {")
    for ns in namespaces:
        if ns:
            out.append(f"\t{go_name(ns)} *{go_name(ns)}Service")
    out.append("}\n")
    out.append("func (c *Client) initServices() {")
    for ns in namespaces:
        if ns:
            out.append(f"\tc.{go_name(ns)} = &{go_name(ns)}Service{{c}}")
    out.append("}\n")
    out.append("// Operations maps every REST operation to its SDK method (Service.Method).")
    out.append("var Operations = map[string]string{")
    for op in ops:
        out.append(
            f"\t{json.dumps(op.method + ' ' + op.path)}: {json.dumps((go_name(op.namespace) + '.' if op.namespace else '') + go_name(op.name))},"
        )
    out.append("}")
    return "\n".join(out) + "\n"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--lang", required=True, choices=["python", "ts", "go"])
    ap.add_argument("--spec", default="spec/openapi.json")
    ap.add_argument("--out", required=True)
    a = ap.parse_args()
    spec = json.load(open(a.spec, encoding="utf-8"))
    code = {"python": py_emit, "ts": ts_emit, "go": go_emit}[a.lang](spec)
    with open(a.out, "w", encoding="utf-8") as f:
        f.write(code)


if __name__ == "__main__":
    main()
