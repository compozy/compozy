package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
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
	t.Run("Should show a phone in both device lists", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(t, map[string]string{
			"GET /api/account/devices": `{"devices":[{"id":"dev_pocket","name":"Pocket","kind":"mobile"}]}`,
			"GET " + contract.RemoteDevicesPath: `{"devices":[{"id":"dev_pocket","name":"Pocket","kind":"mobile",` +
				`"scopes":["sessions:operate"]}]}`,
		})
		for _, tc := range []struct{ command, kind string }{{"account", "Phone"}, {"remote", "mobile"}} {
			stdout, _, err := executeRootCommand(t, newTestDeps(t, client), tc.command, "devices", "list")
			if err != nil {
				t.Fatal(err)
			}
			header, row, _ := strings.Cut(strings.TrimSpace(stdout), "\n")
			if !strings.Contains(header, "KIND") || !slices.Contains(strings.Fields(row), tc.kind) {
				t.Fatalf("%s devices list = %q, want kind %s", tc.command, stdout, tc.kind)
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

// Invariant: a test push prints the stage of each phone and fails when no push service accepted it.
// Owning layer: the remote CLI commands.
func TestRemotePushCommands(t *testing.T) {
	const route = "POST /api/remote/push/test"
	accepted := `{"event_id":"evt","results":[` +
		`{"device_id":"dev_ios","name":"Work iPhone","stage":"provider_accepted","platform":"apns",` +
		`"provider_code":"apns-id"},` +
		`{"device_id":"dev_pixel","stage":"provider_rejected","platform":"fcm","provider_code":"UNREGISTERED"}]}`
	for _, tt := range []struct {
		name, language, response string
		want                     []string
		code                     int
	}{
		{name: "Should print the stage of each phone", language: "en", response: accepted, want: []string{
			"Work iPhone (dev_ios) delivered to Apple",
			"dev_pixel rejected by Google: token no longer valid",
			"1 of 2 phones: the push service accepted the test notification.",
		}},
		{name: "Should print the stages in Portuguese", language: cliPortuguese, response: accepted, want: []string{
			"Work iPhone (dev_ios) entregue à Apple",
			"dev_pixel recusada pelo Google: token não é mais válido",
			"1 de 2 celulares: o serviço de push aceitou a notificação de teste.",
		}},
		{name: "Should fail when every phone was dropped", language: "en", code: 1,
			response: `{"event_id":"evt","results":[{"device_id":"dev_ios","stage":"dropped","reason":"computer_muted"}]}`,
			want: []string{
				"dev_ios dropped: notifications muted for this computer",
				"no push service accepted the test notification",
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tt.language)
			client, calls := newRenameDaemonClient(t, map[string]string{route: tt.response})
			code, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, client), "remote", "push", "test")
			output := strings.Join(strings.Fields(stdout+" "+stderr), " ")
			for _, want := range tt.want {
				if !strings.Contains(output, want) {
					t.Fatalf("output missing %q:\n%s%s", want, stdout, stderr)
				}
			}
			if code != tt.code || strings.Contains(output, "apns-id") || len(calls()) != 1 {
				t.Fatalf("exit code = %d, want %d; calls = %d; output:\n%s", code, tt.code, len(calls()), output)
			}
		})
	}
	const refusal = `{"enabled":true,"last_error":{"code":"invalid_request","message":` +
		`"Compozy Cloud rejected the notification format. Check that the Cloud relay supports expires_at."}}`
	for _, tt := range []struct {
		name, push, language string
		want                 []string
	}{
		{name: "Should show relay format guidance in English", push: refusal, language: "en",
			want: []string{"Push error Compozy Cloud rejected the notification format.",
				"Check that the Cloud relay supports expires_at. (invalid_request)"}},
		{name: "Should show relay format guidance in Portuguese", push: refusal, language: cliPortuguese,
			want: []string{"Erro de push O Compozy Cloud recusou o formato da notificação.",
				"Verifique se o relay do Cloud aceita expires_at. (invalid_request)"}},
		{name: "Should add the push state to the remote status", language: "en",
			push: `{"enabled":true,"preview":"title","recipients":1,"last_event_at":"2026-12-12T12:00:00Z",` +
				`"last_stage":"provider_accepted","last_platform":"apns",` +
				`"last_error":{"code":"cloud_unreachable","message":"Can't reach Compozy Cloud. Retrying."}}`,
			want: []string{
				"Push on · preview title · 1 phone", "(delivered to Apple)",
				"Push error Can't reach Compozy Cloud. Retrying. (cloud_unreachable)",
			}},
		{name: "Should report disabled push in one line", language: "en", push: `{"enabled":false,"preview":"full"}`,
			want: []string{"Push off"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tt.language)
			client, _ := newRenameDaemonClient(t, map[string]string{
				"GET /api/remote": `{"enabled":true,"computer_id":"cmp_1","push":` + tt.push + `}`,
			})
			stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "remote", "status")
			if err != nil {
				t.Fatal(err)
			}
			output := strings.Join(strings.Fields(stdout), " ")
			for _, want := range tt.want {
				if !strings.Contains(output, want) {
					t.Fatalf("status missing %q:\n%s", want, stdout)
				}
			}
		})
	}
}

// Invariant: the remote status names the reason that remote access does not run, in the language of the user.
// Owning layer: the remote CLI commands.
func TestRemoteStatusStartFault(t *testing.T) {
	for _, tt := range []struct{ name, language, want string }{
		{"Should explain a start error", "en", "Remote access is on, but it did not start. Linked as cmp_1. " +
			"Another program uses the port of remote access."},
		{"Should explain a start error in Portuguese", cliPortuguese, "O acesso remoto está ativado, mas não iniciou. " +
			"Computador vinculado como cmp_1. Outro programa usa a porta do acesso remoto."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tt.language)
			client, _ := newRenameDaemonClient(t, map[string]string{
				"GET /api/remote": `{"enabled":true,"computer_id":"cmp_1","diagnosis":{"code":"remote_port_in_use",` +
					`"message":"Another program uses the port of remote access. ` +
					`Stop that program or change the port in config.toml."}}`,
			})
			stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "remote", "status")
			if err != nil {
				t.Fatal(err)
			}
			if output := strings.Join(strings.Fields(stdout), " "); !strings.Contains(output, tt.want) {
				t.Fatalf("status = %q, want %q", output, tt.want)
			}
		})
	}
}
