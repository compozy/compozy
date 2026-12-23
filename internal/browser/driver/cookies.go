package driver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/compozy/compozy/internal/cookiesite"
)

// Cookie is one cookie of a browser jar. Its JSON form is the format of the sealed checkpoints.
type Cookie struct {
	Name, Value, Domain, Path, SameSite, PartitionKey string
	Expires                                           float64
	HTTPOnly, Secure, Session                         bool
	// Opaque marks a partition that no client can name. Such a cookie lives only in the memory of its
	// browser, so it cannot be set again.
	Opaque bool `json:"-"`
}

// CookieID is the identity of a cookie in a browser. A cookie replaces another one with the same ID.
type CookieID struct{ Name, Domain, Path, Partition string }

// ID compares the values of the partition key, because the order of its fields has no meaning.
func (c Cookie) ID() CookieID {
	id := CookieID{Name: c.Name, Domain: c.Domain, Path: c.Path, Partition: c.PartitionKey}
	var key struct {
		TopLevelSite         string `json:"topLevelSite"`
		HasCrossSiteAncestor bool   `json:"hasCrossSiteAncestor"`
	}
	if c.PartitionKey != "" && json.Unmarshal([]byte(c.PartitionKey), &key) == nil {
		id.Partition = strconv.FormatBool(key.HasCrossSiteAncestor) + " " + key.TopLevelSite
	}
	return id
}

// Site is the site that owns the cookie.
func (c Cookie) Site() string { return cookiesite.Of(c.Domain) }

// CookieList is the CDP answer to a read of all cookies.
type CookieList struct {
	Cookies []struct {
		Name      string          `json:"name"`
		Value     string          `json:"value"`
		Domain    string          `json:"domain"`
		Path      string          `json:"path"`
		SameSite  string          `json:"sameSite"`
		Expires   float64         `json:"expires"`
		HTTPOnly  bool            `json:"httpOnly"`
		Secure    bool            `json:"secure"`
		Session   bool            `json:"session"`
		Partition json.RawMessage `json:"partitionKey"`
		Opaque    bool            `json:"partitionKeyOpaque"`
	} `json:"cookies"`
}

func (l CookieList) decode() []Cookie {
	cookies := make([]Cookie, 0, len(l.Cookies))
	for _, w := range l.Cookies {
		c := Cookie{
			Name: w.Name, Value: w.Value, Domain: w.Domain, Path: w.Path, SameSite: w.SameSite,
			Expires: w.Expires, HTTPOnly: w.HTTPOnly, Secure: w.Secure, Session: w.Session, Opaque: w.Opaque,
		}
		if string(w.Partition) != "null" {
			c.PartitionKey = string(w.Partition)
		}
		cookies = append(cookies, c)
	}
	return cookies
}

// CookieParam is one cookie in a CDP write.
type CookieParam struct {
	Name      string          `json:"name"`
	Value     string          `json:"value"`
	Domain    string          `json:"domain"`
	Path      string          `json:"path"`
	SameSite  string          `json:"sameSite,omitempty"`
	Expires   float64         `json:"expires,omitempty"`
	HTTPOnly  bool            `json:"httpOnly"`
	Secure    bool            `json:"secure"`
	Partition json.RawMessage `json:"partitionKey,omitempty"`
}

func cookieParams(cookies []Cookie) ([]CookieParam, error) {
	params := make([]CookieParam, 0, len(cookies))
	for _, c := range cookies {
		p := CookieParam{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, SameSite: c.SameSite,
			HTTPOnly: c.HTTPOnly, Secure: c.Secure,
		}
		if c.Expires > 0 && !c.Session {
			p.Expires = c.Expires
		}
		if c.PartitionKey != "" {
			var partition struct {
				Site string `json:"topLevelSite"`
			}
			if err := json.Unmarshal([]byte(c.PartitionKey), &partition); err != nil || partition.Site == "" {
				return nil, errors.New("invalid cookie partition")
			}
			p.Partition = json.RawMessage(c.PartitionKey)
		}
		params = append(params, p)
	}
	return params, nil
}

// deletedAt is an expiry in the past. A browser deletes a cookie when a client sets it with this expiry.
const deletedAt float64 = 1

// CookieStore has the cookie rules that both drivers share. The driver gives the CDP commands of one jar,
// and holds its cookie lock during each method.
type CookieStore struct {
	Read func(context.Context, *CookieList) error
	Set  func(context.Context, []CookieParam) error
	// Delete is nil without a page. The Network domain of CDP needs one.
	Delete func(ctx context.Context, params map[string]any) error
	Clear  func(context.Context) error
	// SessionOnly makes Merge write without an expiry, so the browser keeps the cookies in memory.
	SessionOnly bool
}

func (s CookieStore) Export(ctx context.Context) ([]Cookie, error) {
	var list CookieList
	if err := s.Read(ctx, &list); err != nil {
		return nil, err
	}
	return list.decode(), nil
}

func (s CookieStore) set(ctx context.Context, params []CookieParam) error {
	if len(params) == 0 {
		return nil
	}
	return s.Set(ctx, params)
}

// Import replaces the entire store. Use it only for the restore of a checkpoint into an empty jar.
func (s CookieStore) Import(ctx context.Context, cookies []Cookie) error {
	params, err := cookieParams(cookies)
	if err != nil {
		return err
	}
	if err := s.Clear(ctx); err != nil {
		return err
	}
	return s.set(ctx, params)
}

// Merge sets cookies from the login record, and deletes the other cookies of the given sites.
func (s CookieStore) Merge(ctx context.Context, set []Cookie, removeSites []string) error {
	if s.SessionOnly {
		set = slices.Clone(set)
		for i := range set {
			set[i].Session = true
		}
	}
	remove := selectSites(removeSites)
	return s.replace(ctx, set, func(site string) bool { return remove[site] })
}

// Replace moves a jar in a runtime switch. It replaces every site that is not in keepSites. The cookies
// keep their expiry.
func (s CookieStore) Replace(ctx context.Context, cookies []Cookie, keepSites []string) error {
	keep := selectSites(keepSites)
	return s.replace(ctx, cookies, func(site string) bool { return !keep[site] })
}

func selectSites(sites []string) map[string]bool {
	set := make(map[string]bool, len(sites))
	for _, site := range sites {
		set[site] = true
	}
	return set
}

func (s CookieStore) replace(ctx context.Context, set []Cookie, selected func(site string) bool) error {
	params, err := cookieParams(set)
	if err != nil {
		return err
	}
	current, err := s.Export(ctx)
	if err != nil {
		return err
	}
	next := make(map[CookieID]bool, len(set))
	for _, c := range set {
		next[c.ID()] = true
	}
	stale := slices.DeleteFunc(current, func(c Cookie) bool { return next[c.ID()] || !selected(c.Site()) })
	if err := s.remove(ctx, stale); err != nil {
		return err
	}
	return s.set(ctx, params)
}

// Remove deletes the given cookies if the browser did not change them after their export.
func (s CookieStore) Remove(ctx context.Context, cookies []Cookie) error {
	current, err := s.Export(ctx)
	if err != nil {
		return err
	}
	return s.remove(ctx, slices.DeleteFunc(current, func(c Cookie) bool { return !slices.Contains(cookies, c) }))
}

func (s CookieStore) remove(ctx context.Context, stale []Cookie) error {
	// No client can name the partition of an opaque cookie. It ends with the browser process.
	stale = slices.DeleteFunc(stale, func(c Cookie) bool { return c.Opaque })
	if len(stale) == 0 {
		return nil
	}
	expired := slices.Clone(stale)
	for i := range expired {
		expired[i].Expires, expired[i].Session = deletedAt, false
	}
	params, err := cookieParams(expired)
	if err != nil {
		return err
	}
	// One command deletes thousands of cookies. Chromium refuses the entire command for one cookie that it
	// cannot parse again, and it does not report a refused cookie. So the next read decides, not this result.
	setErr := s.set(ctx, params)
	left, err := s.remaining(ctx, stale)
	if err != nil || len(left) == 0 {
		return errors.Join(err, ctx.Err())
	}
	for _, c := range left {
		if s.Delete == nil {
			break
		}
		filter := map[string]any{"name": c.Name, "domain": c.Domain, "path": c.Path}
		if c.PartitionKey != "" {
			filter["partitionKey"] = json.RawMessage(c.PartitionKey)
		}
		if err := s.Delete(ctx, filter); err != nil {
			return errors.Join(setErr, err)
		}
	}
	if left, err = s.remaining(ctx, left); err != nil {
		return err
	}
	if len(left) > 0 {
		return errors.Join(setErr, errors.New("the browser kept a cookie that it must delete"))
	}
	return nil
}

// remaining compares the values too, because an open page can set the cookie again.
func (s CookieStore) remaining(ctx context.Context, stale []Cookie) ([]Cookie, error) {
	current, err := s.Export(ctx)
	if err != nil {
		return nil, err
	}
	values := make(map[CookieID]string, len(current))
	for _, c := range current {
		if !c.Opaque {
			values[c.ID()] = c.Value
		}
	}
	return slices.DeleteFunc(stale, func(c Cookie) bool {
		value, ok := values[c.ID()]
		return !ok || value != c.Value
	}), nil
}
