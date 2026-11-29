package providerusage

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/providerenv"
)

const (
	openCodeID          = "opencode"
	openCodeLabel       = "OpenCode"
	openCodeDataHome    = "XDG_DATA_HOME"
	openCodeAccountPath = "/api/integration/opencode"
	openCodeLimitsPath  = "/api/experimental/usage/limits"
)

type openCodeCollector struct {
	now   func() time.Time
	query func(context.Context, Target, string) ([]byte, error)
}

func newOpenCodeCollector(now func() time.Time) *openCodeCollector {
	return &openCodeCollector{now: now, query: queryOpenCode}
}

var (
	_ Collector       = (*openCodeCollector)(nil)
	_ AccountSelector = (*openCodeCollector)(nil)
)

func (*openCodeCollector) ProviderID() string { return openCodeID }

func (*openCodeCollector) SelectorKey(_ []string) string { return openCodeDataHome }

func (c *openCodeCollector) Identity(ctx context.Context, t Target, _ Intent) (CredentialIdentity, error) {
	if t.Route.NativeCommand == "" {
		usage := NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
		usage.Message = "Install OpenCode 2 and configure an opencode acp command to read usage"
		return CredentialIdentity{}, usage
	}
	root := openCodeDataRoot(t)
	if root == "" {
		return CredentialIdentity{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	var integration struct {
		ID          string `json:"id"`
		Connections []struct {
			Type   string `json:"type"`
			ID     string `json:"id"`
			Method string `json:"method"`
		} `json:"connections"`
	}
	if err := c.read(ctx, t, openCodeAccountPath, &integration); err != nil {
		return CredentialIdentity{}, err
	}
	if integration.ID != openCodeID || integration.Connections == nil {
		return CredentialIdentity{}, NewUsageError(ErrorCodeParseError, openCodeLabel)
	}
	if len(integration.Connections) == 0 {
		return CredentialIdentity{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	// OpenCode selects the first connection for this integration.
	active := integration.Connections[0]
	if active.Type != "credential" || (active.Method != "key" && active.Method != "oauth") || active.ID == "" {
		return CredentialIdentity{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	return NewCredentialIdentity(SourceKindCLIRPC, []byte(root+"\x00"+active.ID), ""), nil
}

func (c *openCodeCollector) Collect(ctx context.Context, t Target, _ Intent, _ CredentialIdentity) (Snapshot, error) {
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
	if err := c.read(ctx, t, openCodeLimitsPath, &limits); err != nil {
		return Snapshot{}, err
	}
	if limits == nil {
		return Snapshot{}, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if limits.Workspace.ID == "" {
		return Snapshot{}, NewUsageError(ErrorCodeParseError, openCodeLabel)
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
		{"monthly", "Monthly", WindowKindMonthly, limits.Go.Monthly},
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

func (c *openCodeCollector) read(ctx context.Context, t Target, path string, out any) error {
	raw, err := c.query(ctx, t, path)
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

func queryOpenCode(ctx context.Context, target Target, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// #nosec G204 -- The daemon resolves the configured native binary. API paths are fixed.
	cmd := exec.CommandContext(ctx, target.Route.NativeCommand, "api", "--standalone", "get", path)
	root := openCodeDataRoot(target)
	if root == "" {
		return nil, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return nil, NewUsageError(ErrorCodeAuthMissing, openCodeLabel)
	}
	cmd.Env = providerenv.SetEnvValue(slices.Clone(target.Route.Env), openCodeDataHome, root)
	cmd.Dir = root
	cmd.WaitDelay = time.Second
	var stdout openCodeOutput
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		if errors.Is(err, errOpenCodeOutputLimit) {
			return nil, NewUsageError(ErrorCodeParseError, openCodeLabel)
		}
		return nil, NewUsageError(ErrorCodeProviderUnavailable, openCodeLabel)
	}
	return stdout.buffer.Bytes(), nil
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
	if home := routeEnv(target, "USERPROFILE"); home != "" {
		return home
	}
	return os.Getenv("USERPROFILE")
}

var errOpenCodeOutputLimit = errors.New("OpenCode output exceeds the size limit")

type openCodeOutput struct{ buffer bytes.Buffer }

func (b *openCodeOutput) Write(data []byte) (int, error) {
	if len(data) > MaxResponseBytes-b.buffer.Len() {
		return 0, errOpenCodeOutputLimit
	}
	return b.buffer.Write(data)
}
