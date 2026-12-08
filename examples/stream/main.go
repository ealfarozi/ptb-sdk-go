// Live trades; reconnects and resumes from the last seq automatically.
package main

import (
	"context"
	"fmt"
	"log"
	"os/signal"
	"syscall"

	ptb "github.com/ealfarozi/ptb-sdk-go"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	s, err := ptb.NewStream() // reads PTB_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	_ = s.Subscribe(ctx, ptb.ChannelTrades, []string{"BBCA", "BBRI"}, nil)
	for m, err := range s.Messages(ctx) {
		if err != nil {
			log.Fatal(err)
		}
		switch m.Type {
		case "event":
			fmt.Println(m.Symbol, *m.Seq, string(m.Data))
		case "error":
			fmt.Println("error:", m.Error.Code, m.Error.Message)
		}
	}
}
