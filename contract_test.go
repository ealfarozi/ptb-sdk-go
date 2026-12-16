package ptb

// Calls every endpoint against a mock generated from spec/openapi.json (Prism):
//
//	npx @stoplight/prism-cli mock -p 4010 spec/openapi.json
//	PTB_MOCK_URL=http://127.0.0.1:4010 go test ./...

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

type specParam struct {
	Name     string         `json:"name"`
	In       string         `json:"in"`
	Required bool           `json:"required"`
	Schema   map[string]any `json:"schema"`
}

type specOp struct {
	Parameters  []specParam `json:"parameters"`
	RequestBody *struct {
		Content map[string]struct {
			Example any `json:"example"`
		} `json:"content"`
	} `json:"requestBody"`
}

func TestContractAgainstMock(t *testing.T) {
	mock := os.Getenv("PTB_MOCK_URL")
	if mock == "" {
		t.Skip("PTB_MOCK_URL not set (Prism mock not running)")
	}
	raw, err := os.ReadFile("spec/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]specOp `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	c, _ := New(WithAPIKey("ptbk_test_dummy"), WithBaseURL(mock), WithMaxRetries(0))
	cv := reflect.ValueOf(c)
	n := 0
	for path, item := range spec.Paths {
		for method, op := range item {
			key := strings.ToUpper(method) + " " + path
			t.Run(key, func(t *testing.T) {
				target, ok := Operations[key]
				if !ok {
					t.Fatalf("no SDK method for %s", key)
				}
				var fn reflect.Value
				if svc, m, dotted := strings.Cut(target, "."); dotted {
					fn = cv.Elem().FieldByName(svc).MethodByName(m)
				} else {
					fn = cv.MethodByName(svc)
				}
				ft := fn.Type()
				args := []reflect.Value{reflect.ValueOf(context.Background())}
				for _, p := range op.Parameters {
					if p.In == "path" {
						ex, _ := p.Schema["example"].(string)
						if ex == "" {
							ex = "BBCA"
						}
						// The mock cannot match "/" inside a path parameter (journal "theses/<id>").
						ex, _, _ = strings.Cut(ex, "/")
						args = append(args, reflect.ValueOf(ex))
					}
				}
				if op.RequestBody != nil {
					// Typed bodies (BatchRequest, QuotaEstimateRequest): decode the spec example into the parameter type.
					bt := ft.In(len(args))
					raw, err := json.Marshal(op.RequestBody.Content["application/json"].Example)
					if err != nil {
						t.Fatal(err)
					}
					bv := reflect.New(bt)
					if err := json.Unmarshal(raw, bv.Interface()); err != nil {
						t.Fatalf("%s: example body: %v", key, err)
					}
					args = append(args, bv.Elem())
				} else if method == "put" || method == "patch" || method == "post" {
					// Writes always take a body argument; the mock rejects a body the spec does not declare.
					args = append(args, reflect.Zero(ft.In(len(args))))
				}
				if ft.IsVariadic() && ft.NumIn()-1 <= len(args) {
					out := fn.Call(args)
					checkResult(t, key, out)
					return
				}
				pt := ft.In(len(args))
				pv := reflect.New(pt.Elem())
				for _, p := range op.Parameters {
					if p.In == "query" && p.Required {
						ex, _ := p.Schema["example"].(string)
						if ex == "" {
							ex = "BBCA,BBRI"
						}
						for i := 0; i < pt.Elem().NumField(); i++ {
							if pt.Elem().Field(i).Tag.Get("query") == p.Name {
								pv.Elem().Field(i).SetString(ex)
							}
						}
					}
				}
				args = append(args, pv)
				checkResult(t, key, fn.Call(args))
			})
			n++
		}
	}
	if n != len(Operations) {
		t.Fatalf("spec has %d ops, SDK %d", n, len(Operations))
	}
}

func TestContractRateLimited(t *testing.T) {
	mock := os.Getenv("PTB_MOCK_URL")
	if mock == "" {
		t.Skip("PTB_MOCK_URL not set")
	}
	c, _ := New(WithAPIKey("ptbk_test_dummy"), WithBaseURL(mock), WithMaxRetries(1), WithBackoff(0, 0), WithHeader("Prefer", "code=429"))
	if _, err := c.Stocks.Quote(context.Background(), "BBCA", nil); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("got %v", err)
	}
}

func checkResult(t *testing.T, key string, out []reflect.Value) {
	t.Helper()
	if e := out[1].Interface(); e != nil {
		t.Fatalf("%s: %v", key, e)
	}
	res := out[0].Elem()
	if res.FieldByName("Status").Int() != 200 {
		t.Fatalf("status %d", res.FieldByName("Status").Int())
	}
	b := res.FieldByName("Billing").Interface().(Billing)
	// /quota/estimate is free and carries no billing block; the credit header is always present.
	if b.HeaderCharged == nil || (b.CreditsCharged == nil && key != "POST /quota/estimate") {
		t.Fatalf("billing not parsed: %+v", b)
	}
}
