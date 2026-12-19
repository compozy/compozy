// Package importer checks operator consent for an explicitly supplied browser export.
// It handles selection metadata only. Source adapters own the export and its contents.
package importer

import (
	"context"
	"crypto/rand"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type ErrorCode string

func (code ErrorCode) Error() string { return string(code) }

const (
	ErrOperatorOnly       ErrorCode = "browser_operator_only"
	ErrDisabled           ErrorCode = "browser_cookie_import_disabled"
	ErrAdminRequired      ErrorCode = "remote_scope_denied"
	ErrIncognito          ErrorCode = "browser_incognito_persistence_denied"
	ErrInvalidSource      ErrorCode = "browser_import_invalid_source"
	ErrInvalidDestination ErrorCode = "browser_import_invalid_destination"
	ErrInvalidFilter      ErrorCode = "browser_import_invalid_filter"
	ErrInvalidConsent     ErrorCode = "browser_import_invalid_consent"
	ErrRunning            ErrorCode = "browser_import_source_running"
	ErrFullDiskAccess     ErrorCode = "browser_import_needs_full_disk_access"
	ErrKeychainDenied     ErrorCode = "browser_import_keychain_denied"
	ErrUnsupported        ErrorCode = "browser_unsupported_platform"
	ErrUnavailable        ErrorCode = "browser_import_unavailable"
)

type Status string

const (
	Ready               Status = "ready"
	BrowserRunning      Status = "browser_running"
	NeedsFullDiskAccess Status = "needs_full_disk_access"
	UnsupportedPlatform Status = "unsupported_platform"
	NotInstalled        Status = "not_installed"
	ConsentTTL                 = 60 * time.Second
)

type SourceProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CookieCount int    `json:"cookie_count"`
}

type Source struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Status   Status          `json:"status"`
	Profiles []SourceProfile `json:"profiles"`
}

// Authority comes from the authenticated request context, never request JSON.
type Authority struct {
	OperatorID string
	Operator   bool
	Remote     bool
	Admin      bool
}

type Destination struct {
	ComputerID     string
	ProfileID      string
	WorkspaceID    string
	BrowserProfile string
}

type Selection struct {
	Source        string
	SourceProfile string
	HostFilter    string
	Destination   Destination
}

// Entry identifies an item in the operator's export without exposing its value.
type Entry struct {
	ID   string
	Host string
}

type SourceReader interface {
	ListSources(context.Context) ([]Source, error)
	Entries(ctx context.Context, sourceID, profileID string) ([]Entry, error)
}

type BatchSink interface {
	AcceptSelection(ctx context.Context, destination Destination, entries []Entry) error
}

type Result struct {
	ImportedCount int      `json:"imported_count"`
	SkippedCount  int      `json:"skipped_count"`
	SkippedHosts  []string `json:"skipped_hosts"`
}

type consent struct {
	operator  string
	selection Selection
	expires   time.Time
}

type CookieImporter struct {
	reader  SourceReader
	sink    BatchSink
	enabled func() bool
	now     func() time.Time
	mu      sync.Mutex
	pending map[string]consent
}

func New(reader SourceReader, sink BatchSink, enabled func() bool) *CookieImporter {
	return &CookieImporter{
		reader:  reader,
		sink:    sink,
		enabled: enabled,
		now:     time.Now,
		pending: make(map[string]consent),
	}
}

func (c *CookieImporter) authorize(a Authority) error {
	if !a.Operator || strings.TrimSpace(a.OperatorID) == "" {
		return ErrOperatorOnly
	}
	if a.Remote && !a.Admin {
		return ErrAdminRequired
	}
	if c.enabled == nil || !c.enabled() {
		return ErrDisabled
	}
	if c.reader == nil {
		return ErrUnavailable
	}
	return nil
}

func (c *CookieImporter) Sources(ctx context.Context, a Authority) ([]Source, error) {
	if err := c.authorize(a); err != nil {
		return nil, err
	}
	sources, err := c.reader.ListSources(ctx)
	if err != nil {
		return nil, sourceError(err)
	}
	return sources, nil
}

var sourceID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_. -]{0,127}$`)
var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return !strings.Contains(host, "%")
	}
	if len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (c *CookieImporter) validate(ctx context.Context, a Authority, selection Selection) error {
	if err := c.authorize(a); err != nil {
		return err
	}
	d := selection.Destination
	if strings.EqualFold(strings.TrimSpace(d.BrowserProfile), "incognito") {
		return ErrIncognito
	}
	if strings.TrimSpace(d.ComputerID) == "" || strings.TrimSpace(d.ProfileID) == "" ||
		strings.TrimSpace(d.WorkspaceID) == "" ||
		!sourceID.MatchString(d.BrowserProfile) {
		return ErrInvalidDestination
	}
	if selection.HostFilter != "" && !validHost(selection.HostFilter) {
		return ErrInvalidFilter
	}
	if !sourceID.MatchString(selection.Source) || !sourceID.MatchString(selection.SourceProfile) {
		return ErrInvalidSource
	}
	sources, err := c.reader.ListSources(ctx)
	if err != nil {
		return sourceError(err)
	}
	for _, source := range sources {
		if source.ID != selection.Source {
			continue
		}
		switch source.Status {
		case BrowserRunning:
			return ErrRunning
		case NeedsFullDiskAccess:
			return ErrFullDiskAccess
		case UnsupportedPlatform:
			return ErrUnsupported
		case Ready:
			if slices.ContainsFunc(
				source.Profiles,
				func(p SourceProfile) bool { return p.ID == selection.SourceProfile },
			) {
				return nil
			}
		}
		return ErrInvalidSource
	}
	return ErrInvalidSource
}

func sourceError(err error) error {
	for _, known := range []error{
		ErrRunning, ErrFullDiskAccess, ErrKeychainDenied, ErrInvalidSource,
		ErrUnsupported, context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, known) {
			return known
		}
	}
	return ErrUnavailable
}

// Consent records the exact selection after the operator confirms it.
func (c *CookieImporter) Consent(ctx context.Context, a Authority, s Selection) (string, time.Time, error) {
	if err := c.validate(ctx, a, s); err != nil {
		return "", time.Time{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, item := range c.pending {
		if !now.Before(item.expires) {
			delete(c.pending, id)
		}
	}
	if len(c.pending) >= 256 {
		return "", time.Time{}, ErrUnavailable
	}
	id := rand.Text()
	expires := now.Add(ConsentTTL)
	c.pending[id] = consent{operator: a.OperatorID, selection: s, expires: expires}
	return id, expires, nil
}

func (c *CookieImporter) consume(id string, a Authority, s Selection) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.pending[id]
	if !ok || item.operator != a.OperatorID {
		return false
	}
	delete(c.pending, id)
	return item.selection == s && c.now().Before(item.expires)
}

func (c *CookieImporter) Import(ctx context.Context, a Authority, s Selection, consentID string) (Result, error) {
	if err := c.authorize(a); err != nil {
		return Result{}, err
	}
	if !c.consume(consentID, a, s) {
		return Result{}, ErrInvalidConsent
	}
	if err := c.validate(ctx, a, s); err != nil {
		return Result{}, err
	}
	if c.sink == nil {
		return Result{}, ErrUnavailable
	}
	entries, err := c.reader.Entries(ctx, s.Source, s.SourceProfile)
	if err != nil {
		return Result{}, sourceError(err)
	}
	selected := make([]Entry, 0, len(entries))
	result := Result{SkippedHosts: []string{}}
	skipped := make(map[string]bool)
	for _, entry := range entries {
		host := strings.TrimPrefix(strings.ToLower(entry.Host), ".")
		if !validHost(host) || entry.ID == "" {
			return Result{}, ErrInvalidSource
		}
		if s.HostFilter != "" && host != s.HostFilter {
			result.SkippedCount++
			if !skipped[host] {
				result.SkippedHosts = append(result.SkippedHosts, host)
				skipped[host] = true
			}
			continue
		}
		selected = append(selected, entry)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := c.authorize(a); err != nil {
		return Result{}, err
	}
	if len(selected) > 0 {
		if err := c.sink.AcceptSelection(ctx, s.Destination, selected); err != nil {
			return Result{}, sourceError(err)
		}
	}
	result.ImportedCount = len(selected)
	return result, nil
}
