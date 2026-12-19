package mailrules

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRuleAPIRejectsConflictingScriptsAndForeignSessions(t *testing.T) {
	for _, test := range []struct {
		name, username, scripts string
		want                    error
	}{
		{"other mailbox", "other@example.test", "[]", ErrService},
		{"existing filter", "box@example.test", `[{"id":"A","name":"other","isActive":true}]`, ErrConflict},
		{"api error", "box@example.test", `null`, ErrService},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := client{address: "box@example.test", password: "private-marker", http: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				u, pw, ok := r.BasicAuth()
				if r.URL.Host != "127.0.0.1:8446" || !ok || u != "box@example.test" || pw != "private-marker" {
					t.Fatal("unexpected credential destination")
				}
				var body string
				switch r.URL.Path {
				case "/.well-known/jmap":
					body = `{"username":"` + test.username + `","primaryAccounts":{"urn:ietf:params:jmap:sieve":"A"}}`
				case "/jmap/":
					var v struct{ MethodCalls [][]json.RawMessage }
					if json.NewDecoder(r.Body).Decode(&v) != nil || len(v.MethodCalls) != 1 || string(v.MethodCalls[0][0]) != `"SieveScript/get"` {
						t.Fatal("unexpected request")
					}
					body = `{"methodResponses":[["SieveScript/get",{"accountId":"A","state":"20","list":` + test.scripts + `},"op"]]}`
				default:
					t.Fatal("conflict reached upload")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}}
			if err := c.apply(context.Background(), "nakpanel-42", Settings{Forward: "target@example.test"}); err != test.want {
				t.Fatalf("got %v", err)
			}
		})
	}
}
