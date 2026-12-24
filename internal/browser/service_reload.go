package browser

import (
	"context"
	"net/http"
)

type mainFrameTree struct {
	FrameTree struct {
		Frame struct{ ID, LoaderID, URL, URLFragment, UnreachableURL string }
	}
}

type documentMethod struct {
	loader string
	useGET bool
}

type tabReload struct {
	current documentMethod
	recent  []documentMethod
}

// Redirects reuse the loader. Only the final request determines the method of the document.
func (t *liveTab) requestReloadLocked(loader, method string) {
	if loader == "" || t.info.Runtime != RuntimeHeadless {
		return
	}
	r := &t.nav.reload
	doc := documentMethod{loader: loader, useGET: method == http.MethodPost}
	for i, previous := range r.recent {
		if previous.loader == loader {
			r.recent[i] = doc
			return
		}
	}
	// Bound the lookup for back-forward cache restores to the size of the tab history.
	if len(r.recent) == maxPageHistoryEntries {
		r.recent = r.recent[1:]
	}
	r.recent = append(r.recent, doc)
}

func (t *liveTab) commitReloadLocked(p pageEvent) {
	if t.info.Runtime != RuntimeHeadless {
		return
	}
	r := &t.nav.reload
	for _, doc := range r.recent {
		if doc.loader == p.Frame.LoaderID {
			r.current = doc
			return
		}
	}
	// A cached page or a popup can commit without a request event in this session.
	r.current = documentMethod{
		loader: p.Frame.LoaderID,
		useGET: p.Type == cacheRestore || t.info.OpenerTabID != "" || len(r.recent) != 0,
	}
}

func (t *liveTab) reloadTarget(ctx context.Context, epoch uint64, guard NavGuard) (historyTarget, error) {
	t.mu.Lock()
	doc := t.nav.reload.current
	popup := t.info.Runtime == RuntimeHeadless && t.info.OpenerTabID != ""
	t.mu.Unlock()
	if !doc.useGET && (doc.loader != "" || !popup) {
		return historyTarget{loader: doc.loader}, nil
	}
	// The public tab address can omit the fragment or contain redacted query values.
	var reply mainFrameTree
	if err := t.callPage(ctx, "", epoch, cdpGetFrameTree, nil, &reply); err != nil {
		return historyTarget{}, driverError(err)
	}
	frame := reply.FrameTree.Frame
	if doc.loader != "" && frame.LoaderID != doc.loader {
		return historyTarget{}, errReplacedNavigation
	}
	address := frame.URL + frame.URLFragment
	if frame.UnreachableURL != "" {
		address = frame.UnreachableURL
	}
	return historyTarget{url: address, reloadGET: true}, guard.CheckURL(ctx, address, true)
}
