package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

type metadataPage struct {
	mockPage
	client *cdp.Client
}

func (p metadataPage) DriverGeneration() uint64 { return p.client.DriverGeneration() }

func testMetadataTakeover(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name       string
		late, fail bool
	}{
		{"Should refresh the opener title after a takeover interrupts its only title event", false, false},
		{"Should refresh the title when input recovers after the metadata deadline", true, false},
		{"Should continue to accept title events but never retry a failed recovery", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				local, peer := net.Pipe()
				client := cdp.New(local)
				t.Cleanup(func() { requireOK(t, errors.Join(client.Close(), peer.Close())) })
				requireOK(t, peer.SetDeadline(time.Now().Add(5*time.Second)))
				reader := bufio.NewReader(peer)
				next := func(method, sid string) func(string) {
					t.Helper()
					raw, err := reader.ReadBytes(0)
					requireOK(t, err)
					var cmd struct {
						ID                uint64
						SessionID, Method string
					}
					requireOK(t, json.Unmarshal(raw[:len(raw)-1], &cmd))
					if cmd.Method != method || cmd.SessionID != sid {
						t.Fatalf("Received %s on %s, want %s on %s", cmd.Method, cmd.SessionID, method, sid)
					}
					return func(result string) {
						t.Helper()
						_, err := fmt.Fprintf(peer, `{"id":%d,"sessionId":%q,"result":%s}`+"\x00", cmd.ID, sid, result)
						requireOK(t, err)
					}
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				reads := 0
				page := mockPage{
					PageDriver: &servicePage{},
					call: func(ctx context.Context, _ string, epoch uint64, method string, params, result any) error {
						if method == getHistory {
							return nil
						}
						reads++
						return client.Call(ctx, "home", epoch, method, params, result)
					},
				}
				tab := &liveTab{manager: &Manager{}, driver: metadataPage{page, client}, watchDone: ctx.Done()}
				tab.info.URL, tab.info.Title = "https://example.org/", "home"
				tab.nav.refresh = make(chan struct{}, 1)
				go tab.watchMetadata(ctx)

				// Keep the shared fence open until the title observer sends its event.
				input := make(chan error, 1)
				go func() { input <- client.Call(ctx, "popup", 1, "Input.insertText", nil, nil) }()
				synctest.Wait()
				fence := make(chan error, 1)
				go func() { fence <- client.FenceTakeover(ctx, 2) }()
				synctest.Wait()
				tab.documentMessage(`{"type":"title"}`)
				synctest.Wait()
				if reads != 1 || tab.snapshot().Title != "home" {
					t.Fatalf("During takeover, reads = %d, title = %q", reads, tab.snapshot().Title)
				}
				ackInput := next("Input.insertText", "popup")
				if tc.late {
					next("Runtime.terminateExecution", "popup")(`{}`)
					if err := <-fence; !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("Transfer error = %v", err)
					}
					// The only title event predates the three-second read deadline.
					<-time.After(4 * time.Second)
					synctest.Wait()
					if reads != 1 || client.DriverGeneration() != 2 {
						t.Fatalf("Reads = %d, generation = %d", reads, client.DriverGeneration())
					}
					if tc.fail {
						tab.documentMessage(`{"type":"title"}`)
						synctest.Wait()
						if reads != 2 {
							t.Fatal("The pending transfer blocked the metadata worker.")
						}
						client.EndTarget()
					}
				}
				ackInput(`{}`)
				if err := <-input; !errors.Is(err, cdp.ErrControlLost) {
					t.Fatalf("Popup input during takeover = %v", err)
				}
				if !tc.late {
					requireOK(t, <-fence)
				}
				if tc.fail {
					synctest.Wait()
					if reads != 2 || tab.snapshot().Title != "home" {
						t.Fatalf("A failed transfer retried the title, reads = %d", reads)
					}
					return
				}
				next(cdpEvaluate, "home")(`{"result":{"value":{"url":"https://example.org/","title":"signed in"}}}`)
				synctest.Wait()
				if reads != 2 || tab.snapshot().Title != "signed in" {
					t.Fatalf("After takeover, reads = %d, title = %q", reads, tab.snapshot().Title)
				}
			})
		})
	}
}
