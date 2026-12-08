package ptb

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// DefaultStreamURL is the production WebSocket URL.
const DefaultStreamURL = "wss://api.papertobillion.com/v1/stream"

// Channel is a /v1/stream channel name (see spec/asyncapi.json).
type Channel string

// Channels defined in spec/asyncapi.json.
const (
	ChannelTrades     Channel = "trades"
	ChannelOrderflow  Channel = "orderflow"
	ChannelOrderbook  Channel = "orderbook"
	ChannelHeatmap    Channel = "heatmap"
	ChannelBigTrades  Channel = "bigtrades"
	ChannelBookEvents Channel = "bookevents"
	ChannelQuote      Channel = "quote"
	ChannelIndex      Channel = "index"
	ChannelMarket     Channel = "market"
	ChannelPicks      Channel = "picks"
)

var allChannels = []Channel{ChannelTrades, ChannelOrderflow, ChannelOrderbook, ChannelHeatmap, ChannelBigTrades,
	ChannelBookEvents, ChannelQuote, ChannelIndex, ChannelMarket, ChannelPicks}

// Channels returns every channel defined in spec/asyncapi.json (a fresh copy on each call).
func Channels() []Channel { return append([]Channel(nil), allChannels...) }

// resumable lists the channels the server accepts op "resume" for; it answers
// invalid_resume for any other channel, which is simply re-subscribed after a reconnect.
var resumable = map[Channel]bool{ChannelTrades: true}

// ErrNotResumable is returned by Resume for any channel other than "trades".
var ErrNotResumable = errors.New("ptb: resume is only supported for channel \"trades\"")

// ErrMaxReconnects ends Messages when WithStreamMaxReconnects is exhausted.
var ErrMaxReconnects = errors.New("ptb: stream: max reconnects reached")

// StreamError is the "error" object of a stream message with Type "error"
// (e.g. insufficient_credits, invalid_resume). It does not end the stream.
type StreamError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *StreamError) Error() string { return "ptb: stream: [" + e.Code + "] " + e.Message }

// StreamMessage is one message from /v1/stream. Type is "event", "error", ...
type StreamMessage struct {
	Type          string          `json:"type"`
	Channel       Channel         `json:"channel,omitempty"`
	Symbol        string          `json:"symbol,omitempty"`
	Seq           *int64          `json:"seq,omitempty"`
	Time          string          `json:"time,omitempty"`
	SchemaVersion string          `json:"schema_version,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	Error         *StreamError    `json:"error,omitempty"`
	Raw           json.RawMessage `json:"-"`
}

// StreamOption configures a Stream.
type StreamOption func(*Stream)

// WithStreamURL overrides the stream URL (default $PTB_STREAM_URL or DefaultStreamURL).
func WithStreamURL(u string) StreamOption { return func(s *Stream) { s.url = u } }

// WithStreamAPIKey sets the key (default $PTB_API_KEY).
func WithStreamAPIKey(k string) StreamOption { return func(s *Stream) { s.key = k } }

// WithStreamPingInterval sets the idle ping interval (default 20s).
func WithStreamPingInterval(d time.Duration) StreamOption { return func(s *Stream) { s.ping = d } }

// WithStreamBackoff sets reconnect backoff (default 500ms, 30s).
func WithStreamBackoff(base, max time.Duration) StreamOption {
	return func(s *Stream) { s.backoffBase, s.backoffMax = base, max }
}

// WithStreamMaxReconnects ends Messages with ErrMaxReconnects after n consecutive failed
// reconnects (default: never).
func WithStreamMaxReconnects(n int) StreamOption { return func(s *Stream) { s.maxReconnects = n } }

type sub struct {
	channel Channel
	tf      string
	symbols map[string]bool
	extra   map[string]any
}

// Stream is a WebSocket client with automatic reconnect. After a reconnect every channel is
// re-subscribed; "trades" (the only resumable channel) is first resumed from the last seq.
//
//	s, _ := ptb.NewStream()
//	s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA"}, nil)
//	for msg, err := range s.Messages(ctx) { ... }
type Stream struct {
	url, key                string
	ping                    time.Duration
	backoffBase, backoffMax time.Duration
	maxReconnects           int

	mu       sync.Mutex
	conn     *websocket.Conn
	subs     map[string]*sub
	lastSeq  map[string]int64
	failures int
	// Connects counts successful connections.
	Connects int
}

// NewStream creates a stream client. It connects lazily on Messages.
func NewStream(opts ...StreamOption) (*Stream, error) {
	s := &Stream{
		url: DefaultStreamURL, key: os.Getenv("PTB_API_KEY"), ping: 20 * time.Second,
		backoffBase: 500 * time.Millisecond, backoffMax: 30 * time.Second, maxReconnects: -1,
		subs: map[string]*sub{}, lastSeq: map[string]int64{},
	}
	if u := os.Getenv("PTB_STREAM_URL"); u != "" {
		s.url = u
	}
	for _, o := range opts {
		o(s)
	}
	if s.key == "" {
		return nil, ErrMissingAPIKey
	}
	return s, nil
}

// LastSeq returns the last seq seen for channel/symbol.
func (s *Stream) LastSeq(channel Channel, symbol string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.lastSeq[seqKey(channel, strings.ToUpper(symbol))]
	return v, ok
}

func seqKey(channel Channel, symbol string) string { return string(channel) + ":" + symbol }

func upper(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strings.ToUpper(x)
	}
	return out
}

func opMsg(op string, channel Channel, symbols []string, tf string, extra map[string]any) map[string]any {
	m := map[string]any{"op": op, "channel": channel}
	if len(symbols) > 0 {
		m["symbols"] = symbols
	}
	if tf != "" {
		m["tf"] = tf
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func (s *Stream) send(ctx context.Context, m map[string]any) error {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return nil // replayed on (re)connect
	}
	b, _ := json.Marshal(m)
	return c.Write(ctx, websocket.MessageText, b)
}

// SubscribeOptions are optional fields for Subscribe and Unsubscribe (tf for orderflow, extra
// keys like interval/kind for market). Unsubscribe uses TF only, to pick the same subscription.
type SubscribeOptions struct {
	TF    string
	Extra map[string]any
}

// Subscribe adds symbols on a channel (nil symbols for market-wide channels).
func (s *Stream) Subscribe(ctx context.Context, channel Channel, symbols []string, o *SubscribeOptions) error {
	if o == nil {
		o = &SubscribeOptions{}
	}
	syms := upper(symbols)
	s.mu.Lock()
	k := string(channel) + "|" + o.TF
	x := s.subs[k]
	if x == nil {
		x = &sub{channel: channel, tf: o.TF, symbols: map[string]bool{}, extra: map[string]any{}}
		s.subs[k] = x
	}
	for _, v := range syms {
		x.symbols[v] = true
	}
	for kk, v := range o.Extra {
		x.extra[kk] = v
	}
	s.mu.Unlock()
	return s.send(ctx, opMsg("subscribe", channel, syms, o.TF, o.Extra))
}

// Unsubscribe removes symbols (nil = all) from a channel. Pass the same options as Subscribe
// (only TF is used) to target that subscription.
func (s *Stream) Unsubscribe(ctx context.Context, channel Channel, symbols []string, o *SubscribeOptions) error {
	if o == nil {
		o = &SubscribeOptions{}
	}
	tf := o.TF
	syms := upper(symbols)
	s.mu.Lock()
	k := string(channel) + "|" + tf
	if x := s.subs[k]; x != nil {
		if len(syms) == 0 {
			x.symbols = map[string]bool{}
		}
		for _, v := range syms {
			delete(x.symbols, v)
		}
		if len(x.symbols) == 0 {
			delete(s.subs, k)
		}
	}
	for _, v := range syms {
		delete(s.lastSeq, seqKey(channel, v))
	}
	s.mu.Unlock()
	return s.send(ctx, opMsg("unsubscribe", channel, syms, tf, nil))
}

// Resume explicitly resumes one "trades" symbol from fromSeq (normally automatic after
// reconnect). Other channels return ErrNotResumable.
func (s *Stream) Resume(ctx context.Context, channel Channel, symbol string, fromSeq int64) error {
	if !resumable[channel] {
		return ErrNotResumable
	}
	symbol = strings.ToUpper(symbol)
	s.mu.Lock()
	s.lastSeq[seqKey(channel, symbol)] = fromSeq
	s.mu.Unlock()
	return s.send(ctx, map[string]any{"op": "resume", "channel": channel, "symbol": symbol, "from_seq": fromSeq})
}

// Close closes the connection; Messages ends.
func (s *Stream) Close() error {
	s.mu.Lock()
	c := s.conn
	s.conn = nil
	s.mu.Unlock()
	if c != nil {
		return c.Close(websocket.StatusNormalClosure, "")
	}
	return nil
}

func (s *Stream) connect(ctx context.Context) error {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+s.key)
	h.Set("User-Agent", "ptb-sdk-go/"+Version)
	c, resp, err := websocket.Dial(ctx, s.url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return &APIError{Status: 401, Code: CodeUnauthorized, Message: "stream: key rejected"}
		}
		return err
	}
	c.SetReadLimit(16 << 20)
	s.mu.Lock()
	s.conn = c
	s.Connects++
	// Same order as the official guide: resume trades we already saw, then subscribe everything.
	var msgs []map[string]any
	keys := make([]string, 0, len(s.subs))
	for k := range s.subs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		x := s.subs[k]
		syms := make([]string, 0, len(x.symbols))
		for v := range x.symbols {
			if v != "" {
				syms = append(syms, v)
			}
		}
		sort.Strings(syms)
		for _, v := range syms {
			if seq, ok := s.lastSeq[seqKey(x.channel, v)]; ok && resumable[x.channel] {
				msgs = append(msgs, map[string]any{"op": "resume", "channel": x.channel, "symbol": v, "from_seq": seq})
			}
		}
		msgs = append(msgs, opMsg("subscribe", x.channel, syms, x.tf, x.extra))
	}
	s.mu.Unlock()
	for _, m := range msgs {
		if err := s.send(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

type readResult struct {
	raw []byte
	err error
}

func readLoop(ctx context.Context, c *websocket.Conn, out chan<- readResult) {
	for {
		_, raw, err := c.Read(ctx)
		select {
		case out <- readResult{raw, err}:
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}

// Messages connects (and reconnects) and yields every message until ctx is done or Close is called.
// Pong messages are swallowed. A non-retryable failure is yielded as an error, then the sequence ends.
// Server-side errors (Type "error") are yielded as messages with Error set and do not end it.
func (s *Stream) Messages(ctx context.Context) iter.Seq2[StreamMessage, error] {
	return func(yield func(StreamMessage, error) bool) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		first := true
		for ctx.Err() == nil {
			if !first {
				if s.maxReconnects >= 0 && s.failures >= s.maxReconnects {
					yield(StreamMessage{}, ErrMaxReconnects)
					return
				}
				d := math.Min(float64(s.backoffMax), float64(s.backoffBase)*math.Pow(2, float64(s.failures)))
				s.failures++
				if sleepCtx(ctx, time.Duration(d*(0.5+mrand.Float64()/2))) != nil {
					return
				}
			}
			first = false
			if err := s.connect(ctx); err != nil {
				var ae *APIError
				if errors.As(err, &ae) {
					yield(StreamMessage{}, err)
					return
				}
				continue
			}
			s.mu.Lock()
			c := s.conn
			s.mu.Unlock()
			if c == nil {
				return
			}
			if !s.pump(ctx, c, yield) {
				return
			}
		}
	}
}

// pump reads one connection until it drops. Returns false when iteration must stop.
func (s *Stream) pump(ctx context.Context, c *websocket.Conn, yield func(StreamMessage, error) bool) bool {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	in := make(chan readResult)
	go readLoop(rctx, c, in)
	t := time.NewTimer(s.ping)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			_ = s.send(ctx, map[string]any{"op": "ping"})
			t.Reset(s.ping)
		case r := <-in:
			if r.err != nil {
				s.mu.Lock()
				closedByUs := s.conn == nil
				if s.conn == c {
					s.conn = nil
				}
				s.mu.Unlock()
				return !closedByUs && ctx.Err() == nil
			}
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
			t.Reset(s.ping)
			var m StreamMessage
			if json.Unmarshal(r.raw, &m) != nil {
				continue
			}
			m.Raw = r.raw
			s.mu.Lock()
			s.failures = 0
			if m.Type == "event" && m.Seq != nil && m.Channel != "" {
				s.lastSeq[seqKey(m.Channel, m.Symbol)] = *m.Seq
			}
			s.mu.Unlock()
			if m.Type == "pong" {
				continue
			}
			if !yield(m, nil) {
				return false
			}
		}
	}
}
