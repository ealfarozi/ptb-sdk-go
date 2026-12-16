package ptb

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type captured struct {
	method, path, body, ctype, idem, query string
}

func memberClient(t *testing.T, got *captured, hits *int32) *Client {
	return newTest(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		b, _ := io.ReadAll(r.Body)
		*got = captured{r.Method, r.URL.EscapedPath(), string(b), r.Header.Get("Content-Type"), r.Header.Get("Idempotency-Key"), r.URL.RawQuery}
		writeOK(w, nil, nil) // null data decodes into every response type
	})
}

func TestMemberRoutes(t *testing.T) {
	var got captured
	var hits int32
	c := memberClient(t, &got, &hits)
	ctx := context.Background()
	body := map[string]any{"symbol": "BBCA"}
	cases := []struct {
		name         string
		call         func() error
		method, path string
		body         string
	}{
		{"UpdateWatchlist", func() error { _, err := c.Me.UpdateWatchlist(ctx, body, nil); return err }, "POST", "/me/watchlist", `{"symbol":"BBCA"}`},
		{"Alerts", func() error { _, err := c.Me.Alerts(ctx, &MeAlertsParams{Symbol: "BBCA"}); return err }, "GET", "/me/alerts", ""},
		{"CreateAlert", func() error { _, err := c.Me.CreateAlert(ctx, body, nil); return err }, "POST", "/me/alerts", `{"symbol":"BBCA"}`},
		{"UpdateAlert", func() error {
			_, err := c.Me.UpdateAlert(ctx, "a1", map[string]any{"action": "pause"}, nil)
			return err
		}, "PATCH", "/me/alerts/a1", `{"action":"pause"}`},
		{"DeleteAlert", func() error { _, err := c.Me.DeleteAlert(ctx, "a1", nil); return err }, "DELETE", "/me/alerts/a1", ""},
		{"Notifications", func() error { _, err := c.Me.Notifications(ctx, nil); return err }, "GET", "/me/notifications", ""},
		{"MarkNotificationsRead", func() error { _, err := c.Me.MarkNotificationsRead(ctx, map[string]any{"all": true}, nil); return err }, "POST", "/me/notifications/read", `{"all":true}`},
		{"CreateEpisode", func() error { _, err := c.Me.CreateEpisode(ctx, map[string]any{"mode": "blind"}, nil); return err }, "POST", "/me/episodes", `{"mode":"blind"}`},
		{"RevealEpisode", func() error { _, err := c.Me.RevealEpisode(ctx, "e1", map[string]any{"answer": "up"}, nil); return err }, "POST", "/me/episodes/e1/reveal", `{"answer":"up"}`},
		{"Journal", func() error { _, err := c.Me.Journal(ctx, "theses/abc123", nil); return err }, "GET", "/me/journal/theses/abc123", ""},
		{"CreateJournal", func() error { _, err := c.Me.CreateJournal(ctx, "notes", body, nil); return err }, "POST", "/me/journal/notes", `{"symbol":"BBCA"}`},
		{"UpdateJournal", func() error { _, err := c.Me.UpdateJournal(ctx, "theses/abc123", body, nil); return err }, "PUT", "/me/journal/theses/abc123", `{"symbol":"BBCA"}`},
		{"DeleteJournal", func() error { _, err := c.Me.DeleteJournal(ctx, "notes/n1", nil); return err }, "DELETE", "/me/journal/notes/n1", ""},
		{"Guide", func() error { _, err := c.Guide.Get(ctx, nil); return err }, "GET", "/guide", ""},
		{"ScreenerBrokers", func() error { _, err := c.Screener.Brokers(ctx, nil); return err }, "GET", "/screener/brokers", ""},
		{"ExtremeResults", func() error { _, err := c.Reference.ExtremeResults(ctx, nil); return err }, "GET", "/reference/extreme-results", ""},
	}
	for _, tc := range cases {
		if err := tc.call(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.method != tc.method || !strings.HasSuffix(got.path, tc.path) || strings.TrimSpace(got.body) != tc.body {
			t.Errorf("%s: got %s %s %q", tc.name, got.method, got.path, got.body)
		}
		if tc.body != "" && got.ctype != "application/json" {
			t.Errorf("%s: content-type %q", tc.name, got.ctype)
		}
		if got.idem == "" {
			t.Errorf("%s: no Idempotency-Key", tc.name)
		}
	}
	_, _ = c.Me.Alerts(ctx, &MeAlertsParams{Symbol: "BBCA"})
	if got.query != "symbol=BBCA" {
		t.Errorf("query %q", got.query)
	}
	_, _ = c.Me.CreateAlert(ctx, body, nil, IdempotencyKey("alert-1"))
	if got.idem != "alert-1" {
		t.Errorf("idempotency %q", got.idem)
	}
}

func TestJournalPathRejected(t *testing.T) {
	var got captured
	var hits int32
	c := memberClient(t, &got, &hits)
	ctx := context.Background()
	for _, p := range []string{"", "..", "theses/..", "../account", "theses//x", "/theses", "theses/", "a b", "theses/%2e%2e", "x?y=1", "x#y", strings.Repeat("a", 257)} {
		if _, err := c.Me.Journal(ctx, p, nil); err == nil {
			t.Errorf("Journal(%q) accepted", p)
		}
		if _, err := c.Me.UpdateJournal(ctx, p, map[string]any{}, nil); err == nil {
			t.Errorf("UpdateJournal(%q) accepted", p)
		}
	}
	if hits != 0 {
		t.Fatalf("%d requests sent for rejected paths", hits)
	}
}
