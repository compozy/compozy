package headless

import (
	"context"
	"encoding/json"
	"errors"
)

type Cookie struct {
	Name         string  `json:"name"`
	Value        string  `json:"value"`
	Domain       string  `json:"domain"`
	Path         string  `json:"path"`
	SameSite     string  `json:"sameSite,omitempty"`
	PartitionKey string  `json:"-"`
	Expires      float64 `json:"expires,omitempty"`
	HTTPOnly     bool    `json:"httpOnly"`
	Secure       bool    `json:"secure"`
	Session      bool    `json:"session,omitempty"`
}

type CookieImportReport struct {
	ImportedCount, SkippedCount int
	SkippedHosts                []string
}

type cookieWire struct {
	Cookie
	Partition json.RawMessage `json:"partitionKey,omitempty"`
	Opaque    bool            `json:"partitionKeyOpaque,omitempty"`
}

func (d *Driver) cookieParams() map[string]any {
	p := map[string]any{}
	if d.contextID != "" {
		p["browserContextId"] = d.contextID
	}
	return p
}

func (d *Driver) ExportCookies(ctx context.Context) ([]Cookie, error) {
	d.proc.cookies.Lock()
	defer d.proc.cookies.Unlock()
	if _, err := d.session(""); err != nil {
		return nil, err
	}
	var result struct {
		Cookies []cookieWire `json:"cookies"`
	}
	if err := d.proc.client.Call(ctx, "", 0, "Storage.getCookies", d.cookieParams(), &result); err != nil {
		return nil, err
	}
	cookies := make([]Cookie, 0, len(result.Cookies))
	for _, w := range result.Cookies {
		if w.Opaque {
			return nil, errors.New("cannot export an opaque cookie partition")
		}
		c := w.Cookie
		c.PartitionKey = string(w.Partition)
		cookies = append(cookies, c)
	}
	return cookies, nil
}

func (d *Driver) ImportCookies(ctx context.Context, cookies []Cookie) (CookieImportReport, error) {
	d.proc.cookies.Lock()
	defer d.proc.cookies.Unlock()
	var report CookieImportReport
	if _, err := d.session(""); err != nil {
		return report, err
	}
	values := make([]cookieWire, 0, len(cookies))
	for _, c := range cookies {
		if c.Session {
			c.Expires = 0
			c.Session = false
		}
		w := cookieWire{Cookie: c}
		if c.PartitionKey != "" {
			var partition struct {
				Site string `json:"topLevelSite"`
			}
			if err := json.Unmarshal([]byte(c.PartitionKey), &partition); err != nil || partition.Site == "" {
				return report, errors.New("invalid cookie partition")
			}
			w.Partition = json.RawMessage(c.PartitionKey)
		}
		values = append(values, w)
	}
	params := d.cookieParams()
	if err := d.proc.client.Call(ctx, "", 0, "Storage.clearCookies", params, nil); err != nil {
		return report, err
	}
	if len(values) > 0 {
		params["cookies"] = values
		if err := d.proc.client.Call(ctx, "", 0, "Storage.setCookies", params, nil); err != nil {
			return report, err
		}
	}
	report.ImportedCount = len(values)
	return report, nil
}
