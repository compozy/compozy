package desktoprelay

import (
	"context"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver"
)

// cookies has no lock of its own. The profile lease of the browser profile serializes these calls.
func (d *Driver) cookies() driver.CookieStore {
	return driver.CookieStore{
		Read: func(ctx context.Context, list *driver.CookieList) error {
			return d.Call(ctx, "", 0, "Network.getAllCookies", struct{}{}, list)
		},
		Set: func(ctx context.Context, cookies []driver.CookieParam) error {
			return d.Call(ctx, "", 0, "Network.setCookies", map[string]any{"cookies": cookies}, nil)
		},
		Delete: func(ctx context.Context, params map[string]any) error {
			return d.Call(ctx, "", 0, "Network.deleteCookies", params, nil)
		},
		Clear: func(ctx context.Context) error {
			return d.Call(ctx, "", 0, "Network.clearBrowserCookies", struct{}{}, nil)
		},
	}
}

func (d *Driver) ExportCookies(ctx context.Context) ([]browser.Cookie, error) {
	return d.cookies().Export(ctx)
}

func (d *Driver) ImportCookies(ctx context.Context, cookies []browser.Cookie) (browser.CookieImportReport, error) {
	if err := d.cookies().Import(ctx, cookies); err != nil {
		return browser.CookieImportReport{}, err
	}
	return browser.CookieImportReport{ImportedCount: len(cookies)}, nil
}

func (d *Driver) MergeCookies(ctx context.Context, set []browser.Cookie, removeSites []string) error {
	return d.cookies().Merge(ctx, set, removeSites)
}

func (d *Driver) ReplaceCookies(ctx context.Context, cookies []browser.Cookie, keepSites []string) error {
	return d.cookies().Replace(ctx, cookies, keepSites)
}

func (d *Driver) RemoveCookies(ctx context.Context, cookies []browser.Cookie) error {
	return d.cookies().Remove(ctx, cookies)
}
