package ptb

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

func liveHandler(seen *[]string) http.HandlerFunc {
	// session of 2,500 trades: windows 1501-2500, 501-1500, 1-500.
	return func(w http.ResponseWriter, r *http.Request) {
		bs := r.URL.Query().Get("before_seq")
		*seen = append(*seen, bs+"|"+r.URL.Query().Get("date"))
		lw := map[string]any{"session_trades": 2500}
		switch bs {
		case "":
			lw["from_seq"], lw["to_seq"], lw["trades"], lw["has_older"], lw["next_before_seq"] = 1501, 2500, 1000, true, 1501
		case "1501":
			lw["from_seq"], lw["to_seq"], lw["trades"], lw["has_older"], lw["next_before_seq"] = 501, 1500, 1000, true, 501
		default:
			lw["from_seq"], lw["to_seq"], lw["trades"], lw["has_older"], lw["next_before_seq"] = 1, 500, 500, false, nil
		}
		writeOK(w, []map[string]any{{"side": bs}}, map[string]any{"live_window": lw})
	}
}

func TestLiveWindowsChain(t *testing.T) {
	var seen []string
	c := newTest(t, liveHandler(&seen))
	var from []int64
	for res, err := range LiveWindows[[]StocksSymbolTradesDataItem](c, context.Background(), "/stocks/BBCA/trades", url.Values{"date": {"2026-12-18"}}, 10) {
		if err != nil {
			t.Fatal(err)
		}
		from = append(from, res.Meta.LiveWindow.FromSeq)
	}
	if len(from) != 3 || from[2] != 1 || len(seen) != 3 || seen[0] != "|2026-12-18" || seen[1] != "1501|2026-12-18" || seen[2] != "501|2026-12-18" {
		t.Fatalf("from=%v seen=%v", from, seen)
	}
}

func TestLiveWindowsCap(t *testing.T) {
	var seen []string
	c := newTest(t, liveHandler(&seen))
	n := 0
	for _, err := range LiveWindows[[]StocksSymbolTradesDataItem](c, context.Background(), "/stocks/BBCA/trades", nil, 2) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 || len(seen) != 2 {
		t.Fatalf("n=%d seen=%v", n, seen)
	}
	seen = nil
	for range LiveWindows[[]StocksSymbolTradesDataItem](c, context.Background(), "/stocks/BBCA/trades", nil, 0) {
	}
	if len(seen) != 1 {
		t.Fatalf("maxPages 0 should mean 1, seen=%v", seen)
	}
}

func TestLiveWindowsFinishedSession(t *testing.T) {
	hits := 0
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		writeOK(w, []map[string]any{{"side": "b"}}, map[string]any{"next_cursor": "c1", "has_more": true})
	})
	n := 0
	for res, err := range LiveWindows[[]StocksSymbolTradesDataItem](c, context.Background(), "/stocks/BBCA/trades", url.Values{"date": {"2026-12-17"}}, 5) {
		if err != nil || res.Meta.LiveWindow != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 1 || hits != 1 {
		t.Fatalf("n=%d hits=%d", n, hits)
	}
}

func TestLiveWindowsStartBeforeSeqAndError(t *testing.T) {
	var seen []string
	c := newTest(t, liveHandler(&seen))
	n := 0
	for range LiveWindows[[]StocksSymbolTradesDataItem](c, context.Background(), "/stocks/BBCA/trades", url.Values{"before_seq": {"1501"}}, 5) {
		n++
	}
	if n != 2 || seen[0] != "1501|" || seen[1] != "501|" {
		t.Fatalf("n=%d seen=%v", n, seen)
	}
	e := newTest(t, func(w http.ResponseWriter, r *http.Request) { writeErr(w, 402, "insufficient_credits") })
	errs := 0
	for res, err := range LiveWindows[[]StocksSymbolTradesDataItem](e, context.Background(), "/stocks/BBCA/trades", nil, 3) {
		if err == nil || res != nil {
			t.Fatal("want error")
		}
		errs++
	}
	if errs != 1 {
		t.Fatalf("errs=%d", errs)
	}
}
