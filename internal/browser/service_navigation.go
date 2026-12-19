package browser

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

func (t *liveTab) checkNavigation(ctx context.Context, cfg ServiceConfig, req NavigationRequest) error {
	req.TabID = t.id
	req.Actor = t.owner
	// The desktop relay can request a guard before the tab has a controller.
	ready := true
	if m := t.manager; m != nil {
		m.mu.Lock()
		ready = t.ready
		m.mu.Unlock()
	}
	if ready {
		t.mu.Lock()
		req.FromURL = t.info.URL
		t.mu.Unlock()
		c := t.control
		c.mu.Lock()
		if c.state.Owner != Unclaimed {
			req.Actor = c.owner
		}
		c.mu.Unlock()
	}
	if err := cfg.Guard.Check(ctx, req, cfg.Hooks); err != nil || cfg.PreNavigate == nil {
		return err
	}
	t.mu.Lock()
	tainted := t.info.VaultTainted
	t.mu.Unlock()
	return cfg.PreNavigate(ctx, req, tainted)
}

func (t *liveTab) blockedCount() uint64 { t.mu.Lock(); defer t.mu.Unlock(); return t.blocked }

func (t *liveTab) read(ctx context.Context, expression string, out any) error {
	var reply evaluateReply
	err := t.driver.Call(
		ctx,
		"",
		0,
		cdpEvaluate,
		map[string]any{fieldExpression: expression, fieldReturnByValue: true, fieldSilent: true},
		&reply,
	)
	if err != nil {
		return err
	}
	if reply.ExceptionDetails != nil {
		return invalidAction()
	}
	return json.Unmarshal(reply.Result.Value, out)
}

func (t *liveTab) metadata(ctx context.Context) (SnapshotPage, error) {
	var state struct{ Title, URL, Text string }
	if err := t.read(
		ctx,
		"({title:document.title,url:location.href,text:document.body?.innerText?.slice(0,32768)||''})",
		&state,
	); err != nil {
		return SnapshotPage{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.info.Title = t.values.Scrub(state.Title)
	t.info.URL = t.values.Scrub(state.URL)
	return SnapshotPage{
		TabID:       t.id,
		URL:         t.info.URL,
		Title:       t.info.Title,
		Viewport:    t.info.Viewport,
		VisibleText: t.values.Scrub(state.Text),
	}, nil
}

func (t *liveTab) navigate(
	ctx context.Context,
	epoch uint64,
	r NavigateRequest,
	guard NavGuard,
) (NavigateResult, error) {
	result := NavigateResult{TabID: t.id}
	if r.TimeoutMS < 0 {
		return result, invalidAction()
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 30000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer cancel()
	before := t.blockedCount()
	var err error
	switch {
	case r.Reload && r.URL == "" && r.Direction == "":
		err = t.driver.Call(ctx, "", epoch, "Page.reload", nil, nil)
	case (r.Direction == "back" || r.Direction == "forward") && r.URL == "" && !r.Reload:
		entryID, historyErr := t.historyEntry(ctx, epoch, r.Direction, guard)
		if historyErr != nil {
			return result, historyErr
		}
		err = t.driver.Call(
			ctx,
			"",
			epoch,
			"Page.navigateToHistoryEntry",
			map[string]int{"entryId": entryID},
			nil,
		)
	case r.URL != "" && !r.Reload && r.Direction == "":
		if err := guard.CheckURL(ctx, r.URL, true); err != nil {
			return result, err
		}
		if page, ok := t.driver.(*headlessPage); ok {
			err = page.Navigate(ctx, "", epoch, r.URL)
			// A captured document ends with a 204. Only its own loader can report this expected abort.
			if abort, ok := errors.AsType[*headless.NavigationAborted](err); ok && abort.LoaderID != "" {
				t.mu.Lock()
				if abort.LoaderID == t.media.capturedLoaderID {
					err = nil
				}
				t.mu.Unlock()
			}
		} else {
			err = t.driver.Call(ctx, "", epoch, "Page.navigate", map[string]string{"url": r.URL}, nil)
		}
	default:
		return result, invalidAction()
	}
	return t.navigationResult(ctx, r, result, before, err)
}

func (t *liveTab) navigationResult(
	ctx context.Context,
	r NavigateRequest,
	result NavigateResult,
	before uint64,
	err error,
) (NavigateResult, error) {
	if before != t.blockedCount() {
		return result, navigationBlocked()
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return result, driverError(err)
		}
		result.LoadError = "Chromium could not load the page."
		result.URL = t.values.Scrub(r.URL)
		t.mu.Lock()
		t.info.URL = result.URL
		t.mu.Unlock()
		return result, nil
	}
	if r.Readiness != readinessNone {
		if err := t.until(ctx, func() (bool, error) {
			var state string
			if err := t.read(ctx, "document.readyState", &state); err != nil {
				return false, err
			}
			return (state == "complete" || state == "interactive" && r.Readiness == "domcontentloaded") &&
				(r.Readiness != "network_idle" || t.idle()), nil
		}); err != nil {
			return result, err
		}
	}
	page, err := t.metadata(ctx)
	if err != nil {
		return result, err
	}
	result.Title = page.Title
	result.URL = page.URL
	t.mu.Lock()
	result.HTTPStatus = t.status
	t.mu.Unlock()
	return result, nil
}

func (m *Manager) Navigate(ctx context.Context, a Actor, id string, r NavigateRequest) (out NavigateResult, err error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return out, err
	}
	err = t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		var err error
		out, err = t.navigate(ctx, epoch, r, m.cfg.Guard)
		if err != nil {
			return err
		}
		return m.persist(ctx, t, false)
	})
	return out, err
}

func (t *liveTab) historyEntry(ctx context.Context, epoch uint64, direction string, guard NavGuard) (int, error) {
	var h struct {
		CurrentIndex int
		Entries      []struct {
			ID  int
			URL string
		}
	}
	if err := t.driver.Call(ctx, "", epoch, "Page.getNavigationHistory", nil, &h); err != nil {
		return 0, err
	}
	index := h.CurrentIndex - 1
	if direction == "forward" {
		index += 2
	}
	if index < 0 || index >= len(h.Entries) {
		return 0, invalidAction()
	}
	if err := guard.CheckURL(ctx, h.Entries[index].URL, true); err != nil {
		return 0, err
	}
	return h.Entries[index].ID, nil
}
