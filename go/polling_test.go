package chaskybot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// An unset TimeoutSeconds must not become short polling: the server's own
// default is 0 (answer at once), so forwarding it would make the loop ask again
// with no pause. The runtime fills in DefaultPollTimeoutSeconds instead.
func TestPollingDefaultsUnsetTimeoutToLongPoll(t *testing.T) {
	for name, opts := range map[string]PollingOptions{
		"unset":    {},
		"explicit": {TimeoutSeconds: 10},
	} {
		want := DefaultPollTimeoutSeconds
		if opts.TimeoutSeconds != 0 {
			want = opts.TimeoutSeconds
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			got := make(chan int, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Timeout int `json:"timeout"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				select {
				case got <- body.Timeout:
				default:
				}
				cancel() // one request is enough; ends the loop
				_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
			}))
			defer srv.Close()

			client, err := NewClient(Options{Token: "t", BaseURL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			err = Polling(opts).Run(ctx, TransportDeps{
				Client:   client,
				OnUpdate: func(context.Context, Update) error { return nil },
				OnError:  func(error) {},
			})
			if err != nil {
				t.Fatalf("Run returned %v after cancellation, want nil", err)
			}
			if timeout := <-got; timeout != want {
				t.Fatalf("getUpdates timeout = %d, want %d", timeout, want)
			}
		})
	}
}
