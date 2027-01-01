package session

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/sessionprocess"
)

type RestartNoteKind string

const (
	RestartTerminal   RestartNoteKind = "terminal"
	RestartProcess    RestartNoteKind = "process"
	RestartPermission RestartNoteKind = "permission"
)

type RestartNoteItem struct {
	Monitors []string                 `json:"monitors,omitempty"`
	Kind     RestartNoteKind          `json:"kind"`
	ID       string                   `json:"id,omitempty"`
	Run      int                      `json:"run,omitempty"`
	Process  *sessionprocess.Survivor `json:"process,omitempty"`
}

type RestartNote struct {
	Terminals []RestartNoteItem `json:"terminals,omitempty"`
	At        time.Time         `json:"at"`
	Items     []RestartNoteItem `json:"items"`
}

type RestartNoteResolver func(context.Context, RestartNoteItem) (string, error)

const restartNoteHeader = "[COMPOZY RESTART NOTE - NOT USER INPUT]"

func BuildRestartNote(ctx context.Context, notes []RestartNote, resolve RestartNoteResolver) (string, error) {
	notes = slices.Clone(notes)
	slices.SortStableFunc(notes, func(a, b RestartNote) int { return a.At.Compare(b.At) })
	var out strings.Builder
	for _, note := range notes {
		first := true
		for _, item := range slices.Concat(note.Terminals, note.Items) {
			line, err := resolve(ctx, item)
			if err != nil {
				return "", err
			}
			if line == "" {
				continue
			}
			if out.Len() == 0 {
				out.WriteString(restartNoteHeader)
			}
			if first {
				fmt.Fprintf(
					&out,
					"\nCompozyOS restarted at %s. These items of this session changed:",
					note.At.UTC().Format(time.RFC3339),
				)
				first = false
			}
			out.WriteString("\n- ")
			out.WriteString(line)
		}
	}
	return out.String(), nil
}

func restartNoteField(value string) string {
	value = redact.String(value)
	if redact.ContainsRegisteredSecret(value) {
		return redact.Marker
	}
	return strings.Join(strings.Fields(value), " ")
}

func restartProcessLine(id *sessionprocess.Survivor, p *sessionprocess.Process) string {
	if id == nil || !id.Matches(p) {
		return ""
	}
	command := restartNoteField(strings.Join(diagnostics.RedactArgs(strings.Fields(p.Command)), " "))
	if command == "" {
		command = restartNoteField(p.KernelName)
	}
	var line strings.Builder
	fmt.Fprintf(&line, "Process %d is still alive", id.PID)
	if command != "" {
		line.WriteString(": ")
		line.WriteString(command)
	}
	for _, port := range p.Ports {
		fmt.Fprintf(&line, ", port %d", port)
	}
	line.WriteByte('.')
	return line.String()
}
