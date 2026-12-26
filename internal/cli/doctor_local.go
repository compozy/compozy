package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
)

// The CLI runs these checks, so they work without a daemon.
const (
	doctorLocalConfigID  = "local.config"
	doctorLocalDaemonID  = "local.daemon"
	doctorLocalServiceID = "local.service"
	doctorLocalDiskID    = "local.disk"
	doctorLocalLogID     = "local.log"

	daemonStartCommand     = "compozy daemon start"
	doctorStartLogKey      = "start_log"
	doctorStartLogLines    = 10
	doctorStartLogMaxBytes = 8 << 10

	doctorDiskLowBytes      = 2 << 30
	doctorDiskCriticalBytes = 512 << 20
)

type localDoctor struct {
	deps      commandDeps
	homePaths compozyconfig.HomePaths
	configErr error
	label     func(string) string
	errorText func(error) string
}

func (d *localDoctor) registry() (*doctor.Registry, error) {
	registry := doctor.NewRegistry()
	for _, probe := range []*doctor.ProbeFunc{
		{ProbeID: doctorLocalConfigID, ProbeCategory: contract.CategoryConfig, RunFunc: d.checkConfig},
		{ProbeID: doctorLocalDaemonID, ProbeCategory: contract.CategoryDaemon, RunFunc: d.checkDaemon},
		{ProbeID: doctorLocalServiceID, ProbeCategory: contract.CategoryDaemon, RunFunc: d.checkService},
		{ProbeID: doctorLocalLogID, ProbeCategory: contract.CategoryDaemon, RunFunc: d.checkLog},
		{ProbeID: doctorLocalDiskID, ProbeCategory: contract.CategoryHome, RunFunc: d.checkDisk},
	} {
		if err := registry.Register(probe); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (d *localDoctor) checkConfig(context.Context, *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
	spec := diagnosticspkg.ItemSpec{
		ID: doctorLocalConfigID, Code: contract.CodeConfigValidated, Category: contract.CategoryConfig,
		Title: d.label("Config files are valid"), Message: d.label("The configuration of this home loads."),
		Severity: contract.SeverityOK, DataFreshness: contract.FreshnessLive,
	}
	if d.configErr == nil {
		items := doctorItems(spec)
		agents, _, err := compozyconfig.DiscoverWorkspaceAgentDefs("", nil, d.homePaths, "")
		if err != nil {
			return nil, fmt.Errorf("cli: read user agents: %w", err)
		}
		for _, agent := range agents {
			diagnostics, diagErr := agentToolsetDiagnostics(agent.Name, agent.Toolsets, d.label)
			if diagErr != nil {
				return nil, diagErr
			}
			for i, issue := range diagnostics {
				items = append(items, diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
					ID:   fmt.Sprintf("local.config.toolset.%s.%d", agent.Name, i),
					Code: contract.CodeConfigValidateFailed, Category: contract.CategoryConfig,
					Title: d.label("Unknown agent toolset"), Message: issue.Message,
					Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
				}, diagnosticspkg.WithSuggestedCommand("compozy toolsets list")))
			}
		}
		return items, nil
	}
	spec.Code, spec.Severity = contract.CodeConfigValidateFailed, contract.SeverityError
	spec.Title, spec.Message = d.label("Config files do not load"), d.errorText(d.configErr)
	return doctorItems(spec, diagnosticspkg.WithSuggestedCommand(configValidateCommand)), nil
}

func (d *localDoctor) checkDaemon(context.Context, *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
	info, running, err := daemonInfo(d.homePaths, d.deps)
	if err != nil {
		return nil, err
	}
	spec := diagnosticspkg.ItemSpec{
		ID: doctorLocalDaemonID, Code: contract.CodeDaemonStatusOK, Category: contract.CategoryDaemon,
		Title: d.label("Daemon process runs"), Severity: contract.SeverityOK, DataFreshness: contract.FreshnessLive,
	}
	if running {
		socket := cmp.Or(strings.TrimSpace(info.Socket), d.homePaths.DaemonSocket)
		evidence := diagnosticspkg.WithEvidence(map[string]any{cliPIDKey: info.PID, "socket": socket})
		if _, statErr := os.Stat(socket); !errors.Is(statErr, os.ErrNotExist) {
			spec.Message = fmt.Sprintf(d.label("Process %d owns this home and its socket exists."), info.PID)
			return doctorItems(spec, evidence), nil
		}
		spec.Code, spec.Severity = contract.CodeDaemonStateSuspect, contract.SeverityError
		spec.Title = d.label("Daemon socket is missing")
		spec.Message = fmt.Sprintf(
			d.label("Process %d owns this home, but no command can reach it without its socket."), info.PID,
		)
		return doctorItems(spec, evidence, diagnosticspkg.WithSuggestedCommand("compozy daemon restart")), nil
	}
	owner, err := d.deps.inspectDaemonLock(d.homePaths.DaemonLock)
	if err != nil {
		return nil, err
	}
	if owner.Held {
		spec.Code, spec.Severity = contract.CodeDaemonStateSuspect, contract.SeverityWarn
		spec.Title = d.label("Daemon lock is held")
		spec.Message = fmt.Sprintf(
			d.label("Process %d holds the daemon lock, but no daemon is ready. It can still start or stop."), owner.PID,
		)
		return doctorItems(spec, diagnosticspkg.WithEvidence(map[string]any{cliPIDKey: owner.PID})), nil
	}
	spec.Code, spec.Severity = contract.CodeDaemonUnavailable, contract.SeverityError
	spec.Title = d.label("Daemon does not run")
	spec.Message = d.label("No daemon runs for this home, so only the local checks are complete.")
	return doctorItems(
		spec,
		diagnosticspkg.WithSuggestedCommand(daemonStartCommand),
		diagnosticspkg.WithEvidence(map[string]any{doctorStartLogKey: daemonStartLogTail(d.homePaths)}),
	), nil
}

func (d *localDoctor) checkService(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
	spec := diagnosticspkg.ItemSpec{
		ID: doctorLocalServiceID, Code: contract.CodeDaemonStatusOK, Category: contract.CategoryDaemon,
		Severity: contract.SeverityInfo, DataFreshness: contract.FreshnessLive,
	}
	unknown := func(err error) []contract.DiagnosticItem {
		spec.Code, spec.Severity = contract.CodeDaemonStateSuspect, contract.SeverityWarn
		spec.Title, spec.Message = d.label("User service state is unknown"), d.errorText(err)
		return doctorItems(spec, diagnosticspkg.WithSuggestedCommand("compozy service status"))
	}
	manager, err := d.deps.openUserService(d.homePaths, os.Args[0])
	if err != nil {
		return unknown(err), nil
	}
	registration, err := manager.Registration(ctx)
	if err != nil {
		return unknown(serviceOperationError(err)), nil
	}
	if !registration.Enabled {
		spec.Title = d.label("No user service starts the daemon")
		spec.Message = d.label("The desktop app or `compozy daemon start` starts this daemon after each login.")
		return doctorItems(spec), nil
	}
	info, running, err := daemonInfo(d.homePaths, d.deps)
	if err != nil {
		return unknown(err), nil
	}
	mainPID, err := manager.MainPID(ctx)
	if err != nil {
		return unknown(serviceOperationError(err)), nil
	}
	if running && mainPID != info.PID {
		spec.Code, spec.Severity = contract.CodeDaemonStateSuspect, contract.SeverityWarn
		spec.Title = d.label("Daemon runs outside its user service")
		spec.Message = d.label("The service cannot start this daemon again after a failure. Stop the daemon first.")
		return doctorItems(spec, diagnosticspkg.WithSuggestedCommand("compozy service install")), nil
	}
	spec.Severity = contract.SeverityOK
	spec.Title = d.label("User service starts the daemon")
	spec.Message = d.label("The service manager starts this daemon at each login.")
	return doctorItems(spec), nil
}

func (d *localDoctor) checkDisk(context.Context, *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
	spec := diagnosticspkg.ItemSpec{
		ID: doctorLocalDiskID, Code: contract.CodeHomeDiskSpaceLow, Category: contract.CategoryHome,
		Title: d.label("Free disk space is low"), Severity: contract.SeverityWarn,
		DataFreshness: contract.FreshnessLive,
	}
	free, err := d.deps.freeDiskBytes(d.homePaths.HomeDir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		spec.Code, spec.Title = contract.CodeHomePathMissing, d.label("CompozyOS home does not exist")
		spec.Message = d.label("The first start of the daemon creates this home.")
		return doctorItems(spec, diagnosticspkg.WithSuggestedCommand(daemonStartCommand)), nil
	case err != nil:
		return nil, err
	case free >= doctorDiskLowBytes:
		return nil, nil
	case free < doctorDiskCriticalBytes:
		spec.Code, spec.Severity = contract.CodeHomeDiskSpaceCritical, contract.SeverityError
	}
	spec.Message = fmt.Sprintf(
		d.label("The disk of this home has %d MB free. A write to a database can fail."), free>>20,
	)
	return doctorItems(spec, diagnosticspkg.WithEvidence(map[string]any{"free_bytes": free})), nil
}

// Only counts leave the log. Messages and attributes can contain user data.
func (d *localDoctor) checkLog(ctx context.Context, env *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
	const logTailLimit = 256 << 10
	data, err := readFileTail(d.homePaths.LogFile, logTailLimit)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := env.Now()
	since := now.Add(-24 * time.Hour)
	var warnings, failures int
	for line := range bytes.Lines(data) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var entry struct {
			Level string
			Time  time.Time
		}
		if json.Unmarshal(line, &entry) != nil || entry.Time.Before(since) || entry.Time.After(now) {
			continue
		}
		switch entry.Level {
		case "WARN":
			warnings++
		case "ERROR":
			failures++
		}
	}
	if failures+warnings == 0 {
		return nil, nil
	}
	return doctorItems(diagnosticspkg.ItemSpec{
		ID:       doctorLocalLogID,
		Code:     contract.CodeDaemonStateSuspect,
		Category: contract.CategoryDaemon,
		Title: d.label(
			"Recent daemon log entries",
		),
		Severity:      contract.SeverityWarn,
		DataFreshness: contract.FreshnessOffline,
		Message: fmt.Sprintf(
			d.label("Last 24 hours in the final 256 KiB of compozy.log. Warnings: %d. Errors: %d."),
			warnings,
			failures,
		),
	}, diagnosticspkg.WithEvidence(map[string]any{
		configWarningsKey: warnings, "errors": failures, "tail_bytes": logTailLimit,
	})), nil
}

func doctorItems(spec diagnosticspkg.ItemSpec, options ...diagnosticspkg.ItemOption) []contract.DiagnosticItem {
	return []contract.DiagnosticItem{diagnosticspkg.NewItem(spec, options...)}
}

// daemonStartLogTail keeps the last lines that explain a daemon that stopped before it was ready.
func daemonStartLogTail(homePaths compozyconfig.HomePaths) string {
	data, err := readFileTail(homePaths.DaemonStdioLogFile, doctorStartLogMaxBytes)
	if err != nil {
		return ""
	}
	text := strings.Map(func(char rune) rune {
		if unicode.IsControl(char) && char != '\n' && char != '\t' {
			return -1
		}
		return char
	}, string(data))
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(len(lines)-doctorStartLogLines, 0):], "\n")
}
