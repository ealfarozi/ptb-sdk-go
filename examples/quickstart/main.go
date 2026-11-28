// Quickstart: PTB_API_KEY=... go run ./examples/quickstart
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	ptb "github.com/ealfarozi/ptb-sdk-go"
)

func main() {
	c, err := ptb.New() // reads PTB_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	q, err := c.Stocks.Quote(ctx, "BBCA", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("BBCA last:", q.Data.Last)
	if q.Billing.CreditsCharged != nil {
		fmt.Println("charged:", *q.Billing.CreditsCharged)
	}
	_, err = c.Market.EOD(ctx, &ptb.MarketEODParams{Date: "2026-11-27", Fields: "code,close,value"})
	if errors.Is(err, ptb.ErrInsufficientCredits) {
		fmt.Println("top up first")
	} else if err != nil {
		log.Fatal(err)
	}
}
