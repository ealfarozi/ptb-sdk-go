package ptb

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// LiveWindows walks today's session backwards, one live window (at most 1,000 trades) per page,
// for the trade endpoints that return meta.live_window: /stocks/{symbol}/trades, trades/summary,
// orderflow, big-trades, volume-profile, auction, flow-summary and pressure.
//
// COST: every page is a separate hit of 5 Kredit. maxPages caps the number of requests and is
// required; values below 1 are treated as 1. The first page is the latest window (or the one
// before query's before_seq when set); each next page repeats the request with
// before_seq = meta.live_window.next_before_seq.
//
// Iteration stops after maxPages, when has_older is false or next_before_seq is null, or when the
// response has no live_window (a finished session: that single response is yielded, use the
// *Iter methods for its next_cursor pages). An error is yielded once and ends the iteration.
//
// T is the response data type of the endpoint, e.g. []StocksSymbolTradesDataItem:
//
//	q := url.Values{}
//	for res, err := range ptb.LiveWindows[[]ptb.StocksSymbolTradesDataItem](c, ctx, "/stocks/BBCA/trades", q, 3) {
//	    ...
//	}
func LiveWindows[T any](c *Client, ctx context.Context, path string, query url.Values, maxPages int, opts ...RequestOption) iter.Seq2[*Response[T], error] {
	if maxPages < 1 {
		maxPages = 1
	}
	return func(yield func(*Response[T], error) bool) {
		q := url.Values{}
		for k, v := range query {
			q[k] = append([]string(nil), v...)
		}
		for page := 0; page < maxPages; page++ {
			res, err := do[T](c, ctx, http.MethodGet, path, q, nil, opts...)
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(res, nil) {
				return
			}
			lw := res.Meta.LiveWindow
			if lw == nil || !lw.HasOlder || lw.NextBeforeSeq == nil {
				return
			}
			q.Set("before_seq", strconv.FormatInt(*lw.NextBeforeSeq, 10))
		}
	}
}
