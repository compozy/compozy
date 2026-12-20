package daemon

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type browserProcesses struct{ state *bootState }

func (b browserProcesses) DevServers(ctx context.Context, a browser.Actor) ([]browser.DevServerInfo, error) {
	if b.state.sessionProcesses == nil {
		return nil, nil
	}
	snap, err := b.state.sessionProcesses.Refresh(ctx)
	if err != nil {
		return nil, err
	}
	var out []browser.DevServerInfo
	for _, p := range snap.Processes {
		o := p.Owner
		if o.ProfileID != a.ProfileID ||
			browser.WorkspaceStorageID(
				o.ProfileID,
				o.WorkspaceID,
			) != browser.WorkspaceStorageID(
				a.ProfileID,
				a.WorkspaceID,
			) ||
			o.SessionID == "" {
			continue
		}
		for _, port := range p.Ports {
			out = append(
				out,
				browser.DevServerInfo{
					SessionID: o.SessionID,
					URL:       "http://localhost:" + strconv.Itoa(port),
					Label:     o.Name,
				},
			)
		}
	}
	return out, nil
}

type browserMonitorSource struct{ state *bootState }

func (b browserMonitorSource) SubscribeBrowser(
	ctx context.Context,
	s monitor.Spec,
) (<-chan monitor.BrowserEvent, func(), error) {
	if b.state.browser == nil {
		return nil, nil, errors.New("browser service unavailable")
	}
	return b.state.browser.SubscribeBrowser(ctx, s)
}

func browserPayload(r browser.NavigationRequest, tainted bool) hooks.BrowserPayload {
	p := hooks.BrowserPayload{
		Timestamp:    time.Now().UTC(),
		ProfileID:    r.Actor.ProfileID,
		WorkspaceID:  r.Actor.WorkspaceID,
		TabID:        r.TabID,
		URL:          r.URL,
		TopLevel:     r.TopLevel,
		VaultTainted: tainted,
	}
	if r.Actor.Kind == browser.ActorAgent {
		p.SessionID = r.Actor.ID
	}
	return p
}
func (s *bootState) browserPreNavigate(ctx context.Context, r browser.NavigationRequest, tainted bool) error {
	if s.hookDispatcher == nil {
		return nil
	}
	policy := s.hookDispatcher.BrowserPolicy(r.Actor.ProfileID, r.Actor.WorkspaceID)
	ctx, stop := context.WithTimeout(ctx, time.Duration(policy.ChainTimeoutMS)*time.Millisecond)
	defer stop()
	p := browserPayload(r, tainted)
	p.Actor = string(r.Actor.Kind)
	p.FromURL = r.FromURL
	p.ToURL = r.URL
	p.IsRedirect = r.IsRedirect
	_, err := s.hookDispatcher.DispatchBrowserPreNavigate(ctx, p)
	return err
}

func (s *bootState) browserObservation(
	ctx context.Context,
	r browser.NavigationRequest,
	tainted bool,
	kind string,
) error {
	h := s.hookDispatcher
	if h == nil {
		return nil
	}
	p := browserPayload(r, tainted)
	var err error
	switch kind {
	case monitor.UntilURLMatch:
		_, err = h.DispatchBrowserNavigated(ctx, p)
	case monitor.UntilConsoleError:
		_, err = h.DispatchBrowserConsoleError(ctx, p)
	case browserControlOperation:
		_, err = h.DispatchBrowserControlTaken(ctx, p)
	case "login":
		_, err = h.DispatchBrowserLoginRequested(ctx, p)
	}
	return err
}

type browserRestorer func(context.Context, string, windowmanager.WorkspaceID) (map[string]bool, error)

func (s *bootState) restorableBrowserTabs(
	ctx context.Context,
	profile string,
	ws windowmanager.WorkspaceID,
) (map[string]bool, error) {
	if s.browser == nil {
		return nil, nil
	}
	id := string(ws)
	if ws == windowmanager.UserDesktopWorkspaceID {
		id = workspaceaccess.UserSelector
	}
	return s.browser.RestorableTabs(
		ctx,
		browser.Actor{Kind: browser.ActorSystem, ID: browserSystemActorID, ProfileID: profile, WorkspaceID: id},
		s.browserLoopRunLive(ctx, profile, id),
	)
}

func (s *bootState) browserLoopRunLive(ctx context.Context, profile, ws string) func(string) (bool, error) {
	return func(runID string) (bool, error) {
		runs, ok := any(s.registry).(extensionLoopRunReader)
		if !ok {
			return false, errors.New("loop state is unavailable")
		}
		run, err := runs.GetLoopRun(ctx, looppkg.WorkspaceID(ws), looppkg.RunID(runID))
		if errors.Is(err, looppkg.ErrRunNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if run.ProfileID != profile {
			return false, errors.New("the Loop run and the browser tab have different profiles")
		}
		return !run.Status.Terminal(), nil
	}
}
