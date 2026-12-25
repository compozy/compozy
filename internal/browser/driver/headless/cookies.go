package headless

import (
	"context"

	"github.com/compozy/compozy/internal/browser/driver"
)

// Jar is the cookie store of one browser context. It needs the browser process, but no page.
type Jar struct {
	proc      *process
	contextID string
	page      string
	release   func()
}

// Jar returns the cookie store of the page. It fails after the page closes.
func (d *Driver) Jar() (*Jar, error) {
	root, err := d.session("")
	if err != nil {
		return nil, err
	}
	return &Jar{proc: d.proc, contextID: d.contextID, page: root}, nil
}

// ProcessDone closes when the browser process ends. It identifies the process.
func (j *Jar) ProcessDone() <-chan struct{} { return j.proc.exited }

// Release lets the pool stop an idle browser again. The jar of a page needs no release.
func (j *Jar) Release() {
	if j.release != nil {
		j.release()
	}
}

func (j *Jar) call(ctx context.Context, method, field string, value, result any) error {
	params := map[string]any{}
	if j.contextID != "" {
		params["browserContextId"] = j.contextID
	}
	if field != "" {
		params[field] = value
	}
	return j.proc.client.Call(ctx, "", 0, method, params, result)
}

func (j *Jar) store() driver.CookieStore {
	s := driver.CookieStore{
		// ADR-005 of the login import: Chromium keeps a session cookie in memory, never in its file.
		SessionOnly: true,
		Read: func(ctx context.Context, list *driver.CookieList) error {
			return j.call(ctx, "Storage.getCookies", "", nil, list)
		},
		Set: func(ctx context.Context, cookies []driver.CookieParam) error {
			return j.call(ctx, "Storage.setCookies", "cookies", cookies, nil)
		},
		Clear: func(ctx context.Context) error { return j.call(ctx, "Storage.clearCookies", "", nil, nil) },
	}
	if j.page != "" {
		s.Delete = func(ctx context.Context, params map[string]any) error {
			return j.proc.client.Call(ctx, j.page, 0, "Network.deleteCookies", params, nil)
		}
	}
	return s
}

func (j *Jar) ExportCookies(ctx context.Context) ([]driver.Cookie, error) {
	j.proc.cookies.Lock()
	defer j.proc.cookies.Unlock()
	return j.store().Export(ctx)
}

func (j *Jar) ImportCookies(ctx context.Context, cookies []driver.Cookie) error {
	j.proc.cookies.Lock()
	defer j.proc.cookies.Unlock()
	return j.store().Import(ctx, cookies)
}

func (j *Jar) MergeCookies(ctx context.Context, set []driver.Cookie, removeSites []string) error {
	j.proc.cookies.Lock()
	defer j.proc.cookies.Unlock()
	return j.store().Merge(ctx, set, removeSites)
}

func (j *Jar) ReplaceCookies(ctx context.Context, cookies []driver.Cookie, keepSites []string) error {
	j.proc.cookies.Lock()
	defer j.proc.cookies.Unlock()
	return j.store().Replace(ctx, cookies, keepSites)
}

func (j *Jar) RemoveCookies(ctx context.Context, cookies []driver.Cookie) error {
	j.proc.cookies.Lock()
	defer j.proc.cookies.Unlock()
	return j.store().Remove(ctx, cookies)
}
