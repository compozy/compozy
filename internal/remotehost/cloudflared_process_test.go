package remotehost

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestHostedConnectorDiagnosis(t *testing.T) {
	t.Parallel()
	t.Run("Should recognize blocked Cloudflare edge port across stderr writes (UT-070)", func(t *testing.T) {
		t.Parallel()
		var diagnostics cloudflaredDiagnostics
		for _, chunk := range []string{"unrelated error\nfailed to dial to edge with quic: ", "203.0.113.1:7844\n"} {
			n, err := diagnostics.Write([]byte(chunk))
			if n != len(chunk) || err != nil {
				t.Fatalf("stderr write = %d, %v", n, err)
			}
		}
		const want = "Hosted route can't reach Cloudflare (port 7844 blocked)"
		if got := diagnostics.diagnosis(hostedConnectorStopped); got.Message != want {
			t.Fatalf("diagnosis = %q, want %q", got.Message, want)
		}
	})
	t.Run("Should report the last line of the connector without its token", func(t *testing.T) {
		t.Parallel()
		diagnostics := cloudflaredDiagnostics{token: "tunnel-credential"}
		for _, chunk := range []string{"started\nUnauthorized: bad token tunnel-", "credential\npartial"} {
			if _, err := diagnostics.Write([]byte(chunk)); err != nil {
				t.Fatal(err)
			}
		}
		cause := errors.New("exit status 1")
		err := diagnostics.failure("stopped", cause)
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), "stopped: Unauthorized: bad token [redacted]") {
			t.Fatalf("connector failure = %v, want the redacted last line and the exit status", err)
		}
		if got := diagnostics.diagnosis(hostedConnectorStopped); got != hostedConnectorStopped {
			t.Fatalf("diagnosis = %+v, want %+v", got, hostedConnectorStopped)
		}
	})
}

func TestHostedRouteStateLog(t *testing.T) {
	t.Parallel()
	t.Run("Should log each state change one time across retries", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		route := &hostedRun{
			logger: slog.New(slog.NewTextHandler(&output, nil)), onChange: func(context.Context) {},
		}
		route.view.Store(new(hostedView{status: hostedStatus(hostedStateStarting, RemoteDiagnosis{})}))
		fail := func() {
			for range 3 {
				route.publish(t.Context(), "", "", hostedStateRetrying, hostedDownloadFailed)
				route.publish(t.Context(), "", "", hostedStateStarting, hostedDownloadFailed)
			}
		}
		fail()
		route.publish(t.Context(), "", remoteproto.HostedTunnelActive, remoteproto.HostedRouteReady, RemoteDiagnosis{})
		fail()
		if got := strings.Count(output.String(), "level=WARN"); got != 2 {
			t.Fatalf("warnings = %d, want one for each outage; log=%s", got, output.String())
		}
		if got := strings.Count(output.String(), "level=INFO"); got != 1 {
			t.Fatalf("recovery lines = %d, want 1; log=%s", got, output.String())
		}
		if !strings.Contains(output.String(), "code="+hostedDownloadFailed.Code) {
			t.Fatalf("log = %s, want the reason of the outage", output.String())
		}
	})
}

func TestHostedConnectorProxyEnvironment(t *testing.T) {
	t.Run("Should pass standard proxy variables to cloudflared (UT-133)", func(t *testing.T) {
		expected := map[string]string{
			"HTTP_PROXY":  "http://proxy.test:8080",
			"HTTPS_PROXY": "http://proxy.test:8443",
			"NO_PROXY":    "internal.test",
		}
		for name, value := range expected {
			t.Setenv(name, value)
		}
		env := cloudflaredEnv(t.TempDir(), "tunnel-credential")
		for name, value := range expected {
			if !slices.Contains(env, name+"="+value) {
				t.Errorf("cloudflared did not receive %s", name)
			}
		}
	})
}
