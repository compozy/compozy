package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type renameDaemonCall struct {
	method, path, name string
}

func newRenameDaemonClient(t *testing.T, routes map[string]string) (*daemonClient, func() []renameDaemonCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []renameDaemonCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if r.Method == http.MethodPatch {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode %s %s: %v", r.Method, r.URL.Path, err)
			}
		}
		mu.Lock()
		calls = append(calls, renameDaemonCall{method: r.Method, path: r.URL.Path, name: body.Name})
		mu.Unlock()
		response, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, response); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
			return server.Client().Transport.RoundTrip(r)
		})},
	}
	return client, func() []renameDaemonCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]renameDaemonCall(nil), calls...)
	}
}

func TestAccountDeviceLanguage(t *testing.T) {
	t.Run("Should localize device labels and keep device names, IDs and JSON unchanged", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		devices := `{"devices":[{"id":"dev_self","name":"never","kind":"browser","admin":true,"this_device":true}]}`
		client, _ := newRenameDaemonClient(t, map[string]string{"GET /api/account/devices": devices})
		deps := newTestDeps(t, client)
		output, _, err := executeRootCommand(t, deps, "account", "devices", "list")
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"ÚLTIMO ACESSO", "dev_self", "never (este dispositivo)", "navegador", "sim", "nunca"} {
			if !strings.Contains(output, part) {
				t.Fatalf("account devices missing %q in %q", part, output)
			}
		}
		raw, _, err := executeRootCommand(t, deps, "account", "devices", "list", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var records []struct{ ID, Name, Kind string }
		if err := json.Unmarshal([]byte(raw), &records); err != nil || len(records) != 1 ||
			records[0].ID != "dev_self" || records[0].Name != "never" || records[0].Kind != "browser" {
			t.Fatalf("device JSON = %q, %v", raw, err)
		}
	})
}

func TestAccountDevicesCommands(t *testing.T) {
	t.Parallel()
	devices := `{"devices":[` +
		`{"id":"dev_self","name":"Laptop","kind":"desktop","admin":true,"this_device":true},` +
		`{"id":"dev_phone","name":"Phone","kind":"browser","admin":false}]}`
	t.Run("Should list account devices and mark this device", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(t, map[string]string{"GET /api/account/devices": devices})
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "account", "devices", "list")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"ID", "NAME", "KIND", "ADMIN", "LAST SEEN", "Laptop (this device)", "dev_phone"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("device list missing %q:\n%s", want, stdout)
			}
		}
	})
	t.Run("Should print the device list as JSON", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(t, map[string]string{"GET /api/account/devices": devices})
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "account", "devices", "list", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var listed []map[string]any
		if err := json.Unmarshal(
			[]byte(stdout),
			&listed,
		); err != nil || len(listed) != 2 ||
			listed[1]["id"] != "dev_phone" {
			t.Fatalf("device JSON = %s, error = %v", stdout, err)
		}
	})
	t.Run("Should rename a device and report the old and new names", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{
			"GET /api/account/devices":             devices,
			"PATCH /api/account/devices/dev_phone": `{"id":"dev_phone","name":"Work phone","kind":"browser"}`,
		})
		stdout, _, err := executeRootCommand(
			t, newTestDeps(t, client), "account", "devices", "rename", "dev_phone", "  Work phone ",
		)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(stdout) != "Renamed Phone to Work phone (dev_phone)." {
			t.Fatalf("rename output = %q", stdout)
		}
		recorded := calls()
		if last := recorded[len(recorded)-1]; last.method != http.MethodPatch || last.name != "Work phone" {
			t.Fatalf("rename request = %+v", last)
		}
	})
	t.Run("Should reject a control-character device name before calling the daemon", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{})
		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"account",
			"devices",
			"rename",
			"dev_phone",
			"bad\x07",
		)
		if err == nil ||
			!strings.Contains(err.Error(), "the device name must be 1 to 128 bytes without control characters") {
			t.Fatalf("rename error = %v, want the device name validation error", err)
		}
		if len(calls()) != 0 {
			t.Fatalf("rename calls = %+v, want none", calls())
		}
	})
}

func TestComputerRenameCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should rename an added computer through the computers route", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{
			"GET /api/computers":           `{"computers":[{"id":"cmp_one","name":"Old box","status":"connected"}]}`,
			"PATCH /api/computers/cmp_one": `{"id":"cmp_one","name":"Build box","status":"connected"}`,
		})
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "computer", "rename", "Old box", "Build box")
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(stdout) != "Renamed Old box to Build box (cmp_one)." {
			t.Fatalf("rename output = %q", stdout)
		}
		recorded := calls()
		if last := recorded[len(recorded)-1]; last.path != "/api/computers/cmp_one" || last.name != "Build box" {
			t.Fatalf("rename request = %+v", last)
		}
	})
	t.Run("Should rename this computer through the remote route", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{
			"GET /api/remote":   `{"computer_id":"cmp_self","name":"hostname"}`,
			"PATCH /api/remote": `{"computer_id":"cmp_self","name":"Studio"}`,
		})
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"computer",
			"rename",
			"local",
			"Studio",
			"--json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var status map[string]any
		if err := json.Unmarshal([]byte(stdout), &status); err != nil || status["name"] != "Studio" {
			t.Fatalf("rename JSON = %s, error = %v", stdout, err)
		}
		recorded := calls()
		if last := recorded[len(recorded)-1]; last.path != "/api/remote" || last.name != "Studio" {
			t.Fatalf("rename request = %+v", last)
		}
	})
}
