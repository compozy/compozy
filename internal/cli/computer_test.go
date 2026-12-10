package cli

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestComputerStatusShowsSessionMoveCapability(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		want, identity string
		status         int
	}{
		{"supported", `{"capabilities":["session_move/1"]}`, http.StatusOK},
		{"update required", `{}`, http.StatusOK},
		{"update required", `{"code":"route_not_remote"}`, http.StatusNotFound},
		{"unknown (computer unreachable)", `{"code":"computer_offline"}`, http.StatusServiceUnavailable},
	} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			const computer = `{"id":"cmp_one","name":"Build box","status":"connected"}`
			client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock"), httpClient: &http.Client{
				Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					var body string
					status := http.StatusOK
					switch r.URL.Path {
					case "/api/computers":
						body = `{"computers":[` + computer + `]}`
					case "/api/computers/cmp_one":
						body = computer
					case "/c/cmp_one/api/status/identity":
						body, status = tc.identity, tc.status
					default:
						t.Errorf("unexpected request path %s", r.URL.Path)
						status = http.StatusNotFound
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
				}),
			}}
			out, _, err := executeRootCommand(t, newTestDeps(t, client), "computer", "status", "Build box")
			if err != nil || !strings.Contains(out, "Session moves: "+tc.want) {
				t.Fatalf("computer status = %q, %v, want %q", out, err, tc.want)
			}
		})
	}
}
