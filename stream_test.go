package ptb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type fakeStream struct {
	mu    sync.Mutex
	ops   [][2]any // conn, op
	auth  []string
	conns int
}

func (f *fakeStream) handler(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	f.mu.Lock()
	f.conns++
	conn := f.conns
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.mu.Unlock()
	ctx := r.Context()
	seq := 0
	send := func(m map[string]any) { b, _ := json.Marshal(m); _ = c.Write(ctx, websocket.MessageText, b) }
	for {
		_, raw, err := c.Read(ctx)
		if err != nil {
			return
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		f.mu.Lock()
		f.ops = append(f.ops, [2]any{conn, m})
		f.mu.Unlock()
		switch m["op"] {
		case "subscribe":
			syms, _ := m["symbols"].([]any)
			sym := ""
			if len(syms) > 0 {
				sym = syms[0].(string)
			}
			for i := 0; i < 2; i++ {
				seq++
				send(map[string]any{"type": "event", "channel": m["channel"], "symbol": sym, "seq": seq, "data": map[string]any{"price": 9850}})
			}
			if conn == 1 && (m["channel"] == "trades" || m["channel"] == "orderflow") {
				_ = c.CloseNow()
				return
			}
		case "resume":
			send(map[string]any{"type": "event", "channel": m["channel"], "symbol": m["symbol"], "seq": m["from_seq"].(float64) + 1, "data": map[string]any{}})
			send(map[string]any{"type": "error", "error": map[string]any{"code": "insufficient_credits", "message": "top up"}})
		case "ping":
			send(map[string]any{"type": "pong"})
		}
	}
}

func startFake(t *testing.T) (*fakeStream, string) {
	f := &fakeStream{}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return f, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func TestStreamReconnectResume(t *testing.T) {
	f, url := startFake(t)
	s, err := NewStream(WithStreamAPIKey("ptbk_test_dummy"), WithStreamURL(url), WithStreamBackoff(10*time.Millisecond, 50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Subscribe(ctx, Channel("trades"), []string{"bbca"}, nil)
	var seqs []int64
	var lastErr string
	for m, err := range s.Messages(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == "event" {
			seqs = append(seqs, *m.Seq)
		}
		if m.Type == "error" {
			lastErr = m.Error.Code
			break
		}
	}
	// The client sends resume then subscribe on the second connection; the fake
	// answers resume with an error that ends the loop above, so subscribe may not
	// be recorded yet. Wait for both ops before asserting.
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		n := 0
		for _, o := range f.ops {
			if o[0].(int) == 2 {
				n++
			}
		}
		f.mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.auth[0] != "Bearer ptbk_test_dummy" || f.conns != 2 {
		t.Fatalf("auth=%v conns=%d", f.auth, f.conns)
	}
	var second []map[string]any
	for _, o := range f.ops {
		if o[0].(int) == 2 {
			second = append(second, o[1].(map[string]any))
		}
	}
	first := f.ops[0][1].(map[string]any)
	if first["op"] != "subscribe" || first["symbols"].([]any)[0] != "BBCA" {
		t.Fatalf("first %v", first)
	}
	if len(second) < 2 || second[0]["op"] != "resume" || second[0]["from_seq"].(float64) != 2 || second[1]["op"] != "subscribe" {
		t.Fatalf("second %v", second)
	}
	if len(seqs) < 3 || seqs[0] != 1 || seqs[1] != 2 || seqs[2] != 3 || lastErr != "insufficient_credits" {
		t.Fatalf("seqs=%v err=%s", seqs, lastErr)
	}
}

func TestStreamResumesOnlyTrades(t *testing.T) {
	f, url := startFake(t)
	s, err := NewStream(WithStreamAPIKey("ptbk_test_dummy"), WithStreamURL(url), WithStreamBackoff(10*time.Millisecond, 50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Subscribe(ctx, Channel("orderflow"), []string{"tlkm"}, nil)
	events := 0
	for m, err := range s.Messages(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == "event" {
			events++
			if events >= 4 {
				break
			}
		}
	}
	_ = s.Close()
	s.mu.Lock()
	_, seen := s.lastSeq["orderflow:TLKM"]
	s.mu.Unlock()
	if !seen {
		t.Fatal("expected a last seq for orderflow:TLKM")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conns != 2 {
		t.Fatalf("conns=%d", f.conns)
	}
	var second []map[string]any
	for _, o := range f.ops {
		m := o[1].(map[string]any)
		if m["op"] == "resume" {
			t.Fatalf("unexpected resume for non-trades channel: %v", m)
		}
		if o[0].(int) == 2 {
			second = append(second, m)
		}
	}
	if len(second) == 0 || second[0]["op"] != "subscribe" || second[0]["channel"] != "orderflow" {
		t.Fatalf("second %v", second)
	}
}

func TestStreamExplicitResumeRejectsOtherChannels(t *testing.T) {
	s, err := NewStream(WithStreamAPIKey("ptbk_test_dummy"), WithStreamURL("ws://127.0.0.1:9"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Resume(context.Background(), ChannelOrderflow, "TLKM", 5); !errors.Is(err, ErrNotResumable) {
		t.Fatalf("err=%v", err)
	}
}

func TestStreamPingAndUnsubscribe(t *testing.T) {
	f, url := startFake(t)
	s, _ := NewStream(WithStreamAPIKey("ptbk_test_dummy"), WithStreamURL(url), WithStreamPingInterval(30*time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = s.Subscribe(ctx, Channel("quote"), []string{"BBRI"}, nil)
		time.Sleep(50 * time.Millisecond)
		_ = s.Unsubscribe(ctx, ChannelQuote, []string{"BBRI"}, nil)
	}()
	for range s.Messages(ctx) {
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var ping, unsub bool
	for _, o := range f.ops {
		m := o[1].(map[string]any)
		ping = ping || m["op"] == "ping"
		unsub = unsub || m["op"] == "unsubscribe"
	}
	if !ping || !unsub || f.conns != 1 {
		t.Fatalf("ping=%v unsub=%v conns=%d", ping, unsub, f.conns)
	}
	if _, ok := s.LastSeq(ChannelQuote, "BBRI"); ok {
		t.Fatal("lastSeq not cleared")
	}
}

func TestStreamMaxReconnectsExhausted(t *testing.T) {
	// Nothing listens on this port: every dial fails.
	s, _ := NewStream(WithStreamAPIKey("k"), WithStreamURL("ws://127.0.0.1:1"), WithStreamBackoff(time.Millisecond, 2*time.Millisecond), WithStreamMaxReconnects(2))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got error
	for _, err := range s.Messages(ctx) {
		got = err
	}
	if !errors.Is(got, ErrMaxReconnects) || ctx.Err() != nil {
		t.Fatalf("err=%v ctx=%v", got, ctx.Err())
	}
}

func TestStreamErrorMessageAndClose(t *testing.T) {
	f, url := startFake(t)
	s, _ := NewStream(WithStreamAPIKey("k"), WithStreamURL(url))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Subscribe(ctx, ChannelQuote, []string{"BBRI"}, nil)
	var se *StreamError
	events := 0
	for m, err := range s.Messages(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		if m.Channel != ChannelQuote && m.Type == "event" {
			t.Fatalf("channel %q", m.Channel)
		}
		events++
		if events == 1 {
			// Resume on quote is rejected client-side; send one directly to trigger the fake's error reply.
			_ = s.send(ctx, map[string]any{"op": "resume", "channel": "quote", "symbol": "BBRI", "from_seq": 1})
		}
		if m.Type == "error" {
			se = m.Error
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if se == nil || se.Code != "insufficient_credits" || se.Error() != "ptb: stream: [insufficient_credits] top up" {
		t.Fatalf("stream error %+v", se)
	}
	if ctx.Err() != nil {
		t.Fatal("Messages should end on Close, not on ctx timeout")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conns != 1 {
		t.Fatalf("Close must not reconnect: conns=%d", f.conns)
	}
}

func TestStreamUnsubscribeTF(t *testing.T) {
	s, _ := NewStream(WithStreamAPIKey("k"), WithStreamURL("ws://127.0.0.1:1"))
	ctx := context.Background()
	_ = s.Subscribe(ctx, ChannelOrderflow, []string{"BBCA"}, &SubscribeOptions{TF: "1m"})
	_ = s.Unsubscribe(ctx, ChannelOrderflow, []string{"BBCA"}, nil)
	if len(s.subs) != 1 {
		t.Fatal("unsubscribe without TF must not touch the tf=1m subscription")
	}
	_ = s.Unsubscribe(ctx, ChannelOrderflow, []string{"BBCA"}, &SubscribeOptions{TF: "1m"})
	if len(s.subs) != 0 {
		t.Fatal(s.subs)
	}
}
