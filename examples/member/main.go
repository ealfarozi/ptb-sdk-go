// Member features of the account that owns the key: PTB_API_KEY=... go run ./examples/member
// 1 Kredit per hit (guide: 0). Journal and quiz need active Prime or staff; other accounts get 403.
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
	if g, err := c.Guide.Get(ctx, nil); err == nil { // feature list, 0 Kredit
		fmt.Println(g.Data)
	}
	if a, err := c.Me.Alerts(ctx, &ptb.MeAlertsParams{Symbol: "BBCA"}); err == nil {
		fmt.Println("alerts:", a.Data)
	}
	// "theses/<id>" reads one thesis; ".." is rejected before any request.
	j, err := c.Me.Journal(ctx, "theses", nil)
	var ae *ptb.APIError
	switch {
	case errors.As(err, &ae): // 403 without active Prime
		fmt.Println("journal:", ae.Code, ae.DocsURL)
	case err != nil:
		log.Fatal(err)
	default:
		fmt.Println("theses:", j.Data)
	}
}
