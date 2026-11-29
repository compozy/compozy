package providerusage

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"modernc.org/sqlite"
)

const (
	openCodeID          = "opencode"
	openCodeLabel       = "OpenCode"
	openCodeDataHome    = "XDG_DATA_HOME"
	openCodeDatabaseKey = "OPENCODE_DB"
	openCodeLimitsPath  = "/api/experimental/usage/limits"
)

type openCodeCollector struct {
	now   func() time.Time
	query func(context.Context, Target) ([]byte, error)
}

func newOpenCodeCollector(now func() time.Time) *openCodeCollector {
	return &openCodeCollector{now: now, query: queryOpenCode}
}

var (
	_ Collector       = (*openCodeCollector)(nil)
	_ AccountSelector = (*openCodeCollector)(nil)
)

func (*openCodeCollector) ProviderID() string { return openCodeID }

func (*openCodeCollector) SelectorKey(env []string) string {
	if _, set := envValue(env, openCodeDatabaseKey); set {
		return openCodeDatabaseKey
	}
	return openCodeDataHome
}

func (*openCodeCollector) Identity(ctx context.Context, t Target, _ Intent) (CredentialIdentity, error) {
	account, err := readOpenCodeAccount(ctx, t)
	return account.identity, err
}

type openCodeAccount struct {
	identity        CredentialIdentity
	workspace       string
	automationInUse bool
}

func readOpenCodeAccount(ctx context.Context, t Target) (openCodeAccount, error) {
	if t.Route.NativeCommand == "" {
		usage := NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
		usage.Message = "Install OpenCode 2 and configure an opencode acp command to read usage"
		return openCodeAccount{}, usage
	}
	path := openCodeDatabase(t)
	if path == "" {
		return openCodeAccount{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return openCodeAccount{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if err != nil || !info.Mode().IsRegular() {
		return openCodeAccount{}, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	}
	uri := url.URL{Scheme: "file", Path: store.SqliteFilePath(path)}
	// A standalone server can still hold the WAL checkpoint when the publication fence reads.
	uri.RawQuery = url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(500)"}}.Encode()
	connector, err := sqlite.NewConnector(uri.String())
	if err != nil {
		return openCodeAccount{}, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	var id, workspace string
	var automationInUse bool
	// Match OpenCode's active connection order and read only account metadata.
	err = db.QueryRowContext(ctx, `SELECT id, coalesce(json_extract(value, '$.metadata.orgID'), ''),
		EXISTS (SELECT 1 FROM automation WHERE status = 'active') OR
		EXISTS (SELECT 1 FROM automation AS a JOIN session_inbox AS s ON s.id = a.last_message_id)
		FROM credential WHERE integration_id = 'opencode'
		ORDER BY active DESC, time_created DESC, id DESC LIMIT 1`).Scan(&id, &workspace, &automationInUse)
	if errors.Is(err, sql.ErrNoRows) {
		return openCodeAccount{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if err != nil || id == "" {
		return openCodeAccount{}, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	}
	identity := NewCredentialIdentity(SourceKindCLIRPC, []byte(path+"\x00"+id+"\x00"+workspace), "")
	return openCodeAccount{identity: identity, workspace: workspace, automationInUse: automationInUse}, nil
}

func (c *openCodeCollector) Collect(
	ctx context.Context,
	t Target,
	_ Intent,
	cred CredentialIdentity,
) (Snapshot, error) {
	current, err := readOpenCodeAccount(ctx, t)
	if err != nil {
		return Snapshot{}, err
	}
	if !current.identity.Same(cred) {
		return Snapshot{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if current.automationInUse {
		// The standalone server can claim pending automation work even with automations disabled.
		usage := NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
		usage.Message = "OpenCode usage is unavailable while the database has active or pending automations"
		return Snapshot{}, usage
	}
	var limits *struct {
		Workspace struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"workspace"`
		Go *struct {
			Rolling openCodeMeter `json:"rolling"`
			Weekly  openCodeMeter `json:"weekly"`
			Monthly openCodeMeter `json:"monthly"`
		} `json:"go"`
	}
	if err := c.read(ctx, t, &limits); err != nil {
		return Snapshot{}, err
	}
	if limits == nil {
		return Snapshot{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if limits.Workspace.ID == "" {
		return Snapshot{}, NewUsageError(ErrorCodeParseError, openCodeLabel)
	}
	if current.workspace != "" && current.workspace != limits.Workspace.ID {
		return Snapshot{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if limits.Go == nil {
		usage := NewUsageError(ErrorCodeNoPlan, openCodeLabel)
		usage.Message = "This workspace does not have an OpenCode Go subscription"
		return Snapshot{}, usage
	}

	now := c.now()
	snapshot := Snapshot{
		ProviderID: t.ProviderID, ProviderName: t.ProviderName, Status: StatusOK,
		Source:  &Source{Kind: SourceKindCLIRPC, Label: "OpenCode CLI"},
		Account: &Account{Label: limits.Workspace.Name}, Confidence: ConfidencePercentOnly,
		MeasuredAt: &now, CheckedAt: &now,
	}
	for _, window := range []struct {
		id, label string
		kind      WindowKind
		meter     openCodeMeter
	}{
		{"rolling", "Rolling (5 hours)", WindowKindSession, limits.Go.Rolling},
		{"weekly", weeklyWindowLabel, WindowKindWeekly, limits.Go.Weekly},
		{"monthly", monthlyWindowLabel, WindowKindMonthly, limits.Go.Monthly},
	} {
		meter := window.meter
		if meter.Percent == nil || *meter.Percent < 0 || *meter.Percent > 100 ||
			meter.Limited == nil || meter.ResetsAt == nil || *meter.ResetsAt <= 0 {
			return Snapshot{}, NewUsageError(ErrorCodeParseError, openCodeLabel)
		}
		item := Window{
			ID: window.id, Label: window.label, Kind: window.kind, UsedPercent: meter.Percent,
			ResetsAt: new(time.UnixMilli(*meter.ResetsAt).UTC()),
		}
		if item.Kind == WindowKindSession {
			item.DurationSeconds = new(int64(5 * time.Hour / time.Second))
		}
		snapshot.Windows = append(snapshot.Windows, item)
	}
	return snapshot, nil
}

type openCodeMeter struct {
	Percent  *float64 `json:"percent"`
	Limited  *bool    `json:"limited"`
	ResetsAt *int64   `json:"resetsAt"`
}

func (c *openCodeCollector) read(ctx context.Context, t Target, out any) error {
	raw, err := c.query(ctx, t)
	if err != nil {
		return err
	}
	var envelope struct {
		Data jsontext.Value `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || json.Unmarshal(envelope.Data, out) != nil {
		return NewUsageError(ErrorCodeParseError, openCodeLabel)
	}
	return nil
}

func queryOpenCode(ctx context.Context, target Target) (_ []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	path := openCodeDatabase(target)
	env := slices.Clone(target.Route.Env)
	if root := openCodeDataRoot(target); root != "" {
		env = providerenv.SetEnvValue(env, openCodeDataHome, root)
	}
	env = providerenv.SetEnvValue(env, openCodeDatabaseKey, path)
	env = providerenv.SetEnvValue(env, "OPENCODE_CONFIG_CONTENT", `{"automations":false}`)
	env = providerenv.SetEnvValue(env, "OPENCODE_CONFIG_PROJECT_DISABLE", "1")
	env = providerenv.SetEnvValue(env, "OPENCODE_DISABLE_MODELS_FETCH", "1")
	proc, err := subprocess.Launch(ctx, subprocess.LaunchConfig{
		Command:          target.Route.NativeCommand,
		Executable:       target.Route.NativeCommand,
		Args:             []string{"api", "--standalone", "get", openCodeLimitsPath},
		Dir:              filepath.Dir(path),
		Env:              env,
		DisableTransport: true,
		ShutdownTimeout:  time.Second,
		StderrTransform:  func(string) string { return "[redacted]" },
		Logger:           slog.New(slog.DiscardHandler),
	})
	if err != nil {
		return nil, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	}
	stdout := proc.Stdout()
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stopCancel()
		if stopErr := proc.Shutdown(stopCtx); stopErr != nil && err == nil {
			err = NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
		}
	}()
	defer stdout.Close()
	closed := make(chan struct{})
	stopClose := context.AfterFunc(ctx, func() {
		defer close(closed)
		if err := stdout.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			slog.Debug("provider_usage.opencode_stdout_close", "error_code", ErrorCodeProviderUnavailable)
		}
	})
	defer func() {
		if !stopClose() {
			<-closed
		}
	}()
	raw, readErr := io.ReadAll(io.LimitReader(stdout, MaxResponseBytes+1))
	if len(raw) > MaxResponseBytes {
		return nil, NewUsageError(ErrorCodeParseError, openCodeLabel)
	}
	if readErr != nil {
		return nil, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	}
	select {
	case <-ctx.Done():
		return nil, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	case <-proc.Done():
		if err := proc.Wait(); err != nil {
			return nil, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
		}
	}
	return raw, nil
}

func openCodeDatabase(target Target) string {
	root := openCodeDataRoot(target)
	name, explicit := routeEnvValue(target, openCodeDatabaseKey)
	if explicit && name == ":memory:" {
		return ""
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	if explicit && target.ProviderID != openCodeID {
		return ""
	}
	if root != "" && (!explicit || name != "") {
		if name == "" {
			name = "opencode.db"
		}
		return filepath.Join(root, openCodeID, name)
	}
	return ""
}

func openCodeDataRoot(target Target) string {
	if root := routeEnv(target, openCodeDataHome); root != "" {
		if filepath.IsAbs(root) {
			return filepath.Clean(root)
		}
		return ""
	}
	if home := openCodeHome(target); target.ProviderID == openCodeID && filepath.IsAbs(home) {
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

func openCodeHome(target Target) string {
	if runtime.GOOS != "windows" {
		return routeEnv(target, "HOME")
	}
	home, _ := subprocess.LookupEnv(target.Route.Env, "USERPROFILE")
	return home
}
