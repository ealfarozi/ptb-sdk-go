// Iterate every done trade of a finished session (1 Kredit per 1,000-row page).
package main

import (
	"context"
	"fmt"
	"log"

	ptb "github.com/ealfarozi/ptb-sdk-go"
)

func main() {
	c, err := ptb.New()
	if err != nil {
		log.Fatal(err)
	}
	var total int64
	for t, err := range c.Stocks.TradesIter(context.Background(), "BBCA", &ptb.StocksSymbolTradesParams{Date: "2026-11-26"}) {
		if err != nil {
			log.Fatal(err)
		}
		total += t.Lots
	}
	fmt.Println("total lots:", total)
}
