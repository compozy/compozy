package procutil

import (
	"bytes"
	"context"
	"errors"
	"time"
)

// ScannedProcess retains only attribution markers, never the complete environment.
type ScannedProcess struct {
	PID, PPID, PGID                     int
	StartedAt                           time.Time
	KernelToken                         string
	KernelName                          string
	SessionID, Home, Profile, Workspace string
	TerminalRun                         string
	Argv0, Command, CWD                 string
	ConnectorExecutable                 string
	RemoteConnector                     bool
	AttributionUnreadable               bool
	Ports                               []int
	Zombie                              bool
	KernelThread                        bool
}

// ScannedTermination selects one process to stop.
type ScannedTermination struct {
	Process ScannedProcess
	// Lineage marks a durable lineage identity that the session process service verified. Lineage
	// authority permits only an individual PID signal, never an inferred group signal.
	Lineage bool
}

type ProcessSnapshot struct {
	Supported bool
	// Complete is true only when missing rows can be treated as absent processes.
	Complete  bool
	ScannedAt time.Time
	Duration  time.Duration
	Processes []ScannedProcess
}

func ScanProcesses(ctx context.Context) (ProcessSnapshot, error) {
	start := time.Now()
	processes, complete, err := scanProcesses(ctx, true, 0)
	return ProcessSnapshot{
		Supported: processScanSupported,
		Complete:  complete && err == nil,
		ScannedAt: start.UTC(),
		Duration:  time.Since(start),
		Processes: processes,
	}, err
}

// ScanProcessesForExit is a host scan that can prove absence. Unlike ScanProcesses, it is incomplete when
// a listed process exits before its markers are read, because that process can leave an unlisted child.
func ScanProcessesForExit(ctx context.Context) (ProcessSnapshot, error) {
	start := time.Now()
	processes, complete, err := scanProcessesForExit(ctx)
	return ProcessSnapshot{
		Supported: processScanSupported,
		Complete:  complete && err == nil,
		ScannedAt: start.UTC(),
		Duration:  time.Since(start),
		Processes: processes,
	}, err
}

// ScanProcessGroup reads attribution markers only for processes in the specified group.
// The second result reports whether the scan can be used to verify absence.
func ScanProcessGroup(ctx context.Context, pgid int) ([]ScannedProcess, bool, error) {
	if pgid <= 1 {
		return nil, false, errors.New("process group ID must exceed 1")
	}
	return scanProcessGroup(ctx, pgid)
}

var compozyEnvMarkerPrefix = []byte("COMPOZY_")

func processMarkers(p *ScannedProcess, env []byte) {
	if !bytes.Contains(env, compozyEnvMarkerPrefix) {
		return
	}
	for entry := range bytes.SplitSeq(env, []byte{0}) {
		key, value, found := bytes.Cut(entry, []byte{'='})
		if !found {
			continue
		}
		switch string(key) {
		case "COMPOZY_TERMINAL_RUN":
			p.TerminalRun = string(value)
		case "COMPOZY_SESSION_ID":
			p.SessionID = string(value)
		case "COMPOZY_REMOTE_CONNECTOR":
			p.RemoteConnector = string(value) == "1"
		case "COMPOZY_HOME":
			p.Home = string(value)
		case "COMPOZY_PROFILE_ID":
			p.Profile = string(value)
		case "COMPOZY_WORKSPACE_ID":
			p.Workspace = string(value)
		}
	}
}

// ScanProcessTree reads host-wide lineage without loading process environments.
func ScanProcessTree(ctx context.Context) (ProcessSnapshot, error) {
	start := time.Now()
	rows, complete, err := scanProcesses(ctx, false, 0)
	return ProcessSnapshot{
		Supported: processScanSupported,
		Complete:  complete && err == nil,
		ScannedAt: start.UTC(),
		Duration:  time.Since(start),
		Processes: rows,
	}, err
}

// ScanProcessDescendants reads the roots, their descendants, and individually watched PIDs.
func ScanProcessDescendants(ctx context.Context, roots, watched []int) (ProcessSnapshot, error) {
	start := time.Now()
	rows, complete, err := scanProcessDescendants(ctx, roots, watched)
	return ProcessSnapshot{
		Supported: processScanSupported,
		Complete:  complete && err == nil,
		ScannedAt: start.UTC(),
		Duration:  time.Since(start),
		Processes: rows,
	}, err
}

// EnrichProcesses adds best-effort cwd and listener metadata to already attributed rows.
func EnrichProcesses(ctx context.Context, rows []ScannedProcess) {
	original := make([]struct{ argv0, command string }, len(rows))
	for i := range rows {
		original[i].argv0, original[i].command = rows[i].Argv0, rows[i].Command
	}
	enrichProcesses(ctx, rows)
	for i, p := range rows {
		current, err := scanProcessIdentity(p.PID)
		if err != nil || !current.StartedAt.Equal(p.StartedAt) {
			rows[i].Argv0, rows[i].Command = original[i].argv0, original[i].command
			rows[i].CWD = ""
			rows[i].Ports = []int{}
		}
	}
}

func InspectProcess(pid int) (ScannedProcess, error) { return scanProcessIdentity(pid) }
