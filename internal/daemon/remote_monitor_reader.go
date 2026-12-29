package daemon

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/remoteclient"
	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type remoteMonitorReader struct {
	registry func() *computers.Registry
}

var _ monitor.RemoteReader = remoteMonitorReader{}

func (r remoteMonitorReader) SessionStates(
	ctx context.Context,
	computer string,
	ids []string,
	initial bool,
) (map[string]monitor.SessionState, error) {
	var states map[string]monitor.SessionState
	err := r.read(ctx, computer, initial, core.MonitorSessionsPath, ids, &states)
	return states, err
}

func (r remoteMonitorReader) TerminalStates(
	ctx context.Context,
	computer string,
	targets []monitor.TerminalCondition,
	initial bool,
) (map[monitor.TerminalCondition]monitor.TerminalState, error) {
	var states []monitor.TerminalState
	if err := r.read(ctx, computer, initial, core.MonitorTerminalsPath, targets, &states); err != nil {
		return nil, err
	}
	if len(states) != len(targets) {
		return nil, computers.ErrRequestFailed
	}
	results := make(map[monitor.TerminalCondition]monitor.TerminalState, len(targets))
	for i, target := range targets {
		results[target] = states[i]
	}
	return results, nil
}

func changedMonitorLink() error {
	failure := nativeComputerToolError(toolspkg.ToolIDMonitorCreate, "computer_connection_changed",
		"The connection changed. Try again.", http.StatusConflict, nil)
	failure.Retryable = true
	return failure
}

func (r remoteMonitorReader) read(
	ctx context.Context,
	computer string,
	initial bool,
	path string,
	input, output any,
) error {
	var link computers.Link
	if initial {
		link = sourceComputerLink(ctx)
		if link == nil || string(link.ID()) != computer || !link.Current(ctx) {
			return changedMonitorLink()
		}
	} else {
		registry := r.registry()
		if registry == nil {
			return computers.ErrOffline
		}
		view, err := registry.Get(ctx, remoteproto.ComputerID(computer))
		if err != nil || view.Status != computers.Connected {
			return computers.ErrOffline
		}
		link, err = registry.Link(ctx, remoteproto.ComputerID(computer))
		if err != nil {
			return err
		}
	}
	err := readMonitorBatch(ctx, link, path, input, output)
	if initial {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, computers.ErrOffline) || !link.Current(ctx) {
			return changedMonitorLink()
		}
		return asComputerToolError(toolspkg.ToolIDMonitorCreate, err)
	}
	return err
}

func readMonitorBatch(ctx context.Context, link computers.Link, path string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := link.RoundTrip(req, computers.WaitQuick)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return remoteclient.ResponseFailure(resp)
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, 12<<20), output)
}
