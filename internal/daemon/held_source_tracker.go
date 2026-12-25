package daemon

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/filesnap"
)

const (
	heldSourceRetryBase    = time.Minute
	heldSourceRetryMax     = time.Hour
	heldSourceMessageBytes = 1024
)

// heldSourceTracker keeps the items that each publisher left out in its last pass. It logs a
// problem once, and it tells the recovery worker when a new attempt is useful.
type heldSourceTracker struct {
	mu          sync.Mutex
	logger      *slog.Logger
	now         func() time.Time
	byPublisher map[string]heldSources
	// sharedFiles are the user config files. Each project and profile also reads them.
	sharedFiles []string
	files       map[string]filesnap.Snapshot
	retryAt     time.Time
	retryDelay  time.Duration
}

// heldSourceReport joins the items that have the same cause. One broken user config, for example,
// holds every project.
type heldSourceReport struct {
	kind    heldSourceKind
	names   []string
	path    string
	message string
	files   []string
}

func newHeldSourceTracker(
	logger *slog.Logger,
	now func() time.Time,
	sharedFiles ...string,
) *heldSourceTracker {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &heldSourceTracker{
		logger: logger, now: now, byPublisher: make(map[string]heldSources), sharedFiles: sharedFiles,
	}
}

// report replaces the held items of one publisher.
func (t *heldSourceTracker) report(ctx context.Context, publisher string, held heldSources) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	before, described := t.reportsLocked()
	delete(t.byPublisher, publisher)
	if len(held) > 0 {
		current := slices.Clone(held)
		for idx := range current {
			current[idx].message = heldSourceMessage(current[idx].err)
		}
		t.byPublisher[publisher] = current
	}
	after, _ := t.reportsLocked()
	found := false
	for _, key := range slices.Sorted(maps.Keys(after)) {
		if _, known := described[key]; known {
			continue
		}
		found = true
		item := after[key]
		t.logger.WarnContext(
			ctx, "daemon: source held back",
			"kind", string(item.kind), "names", item.names, "path", item.path, "error", item.message,
		)
	}
	for _, key := range slices.Sorted(maps.Keys(before)) {
		item := before[key]
		if item.isIn(after) {
			continue
		}
		t.logger.InfoContext(
			ctx, "daemon: source no longer held back",
			"kind", string(item.kind), "names", item.names, "path", item.path,
		)
	}
	if found {
		t.files = nil
		t.retryDelay = heldSourceRetryBase
		t.retryAt = t.now().Add(t.retryDelay)
	}
}

// due reports whether a held item can load now. A change of its files makes a new attempt useful.
// A temporary cause leaves no change, so the tracker also asks for an attempt after a growing delay.
func (t *heldSourceTracker) due() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	reports, _ := t.reportsLocked()
	t.mu.Unlock()
	if len(reports) == 0 {
		return false
	}
	current := captureHeldFiles(reports, t.sharedFiles)

	t.mu.Lock()
	defer t.mu.Unlock()
	previous := t.files
	t.files = current
	now := t.now()
	switch {
	case previous != nil && !filesnap.Equal(previous, current):
		t.retryDelay = heldSourceRetryBase
	case !now.Before(t.retryAt):
		t.retryDelay = min(t.retryDelay*2, heldSourceRetryMax)
	default:
		return false
	}
	t.retryAt = now.Add(t.retryDelay)
	return true
}

func captureHeldFiles(reports map[string]*heldSourceReport, shared []string) map[string]filesnap.Snapshot {
	paths := slices.Clone(shared)
	for _, item := range reports {
		paths = append(paths, item.files...)
	}
	current := make(map[string]filesnap.Snapshot, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		current[path] = filesnap.FromInfo(path, info)
	}
	return current
}

// HeldSourceDiagnostics lists the held items for compozy status and compozy doctor.
func (t *heldSourceTracker) HeldSourceDiagnostics() []contract.ConfigLayerDiagnosticPayload {
	reports := t.snapshot()
	items := make([]contract.ConfigLayerDiagnosticPayload, 0, len(reports))
	for idx := range reports {
		item := &reports[idx]
		profileName := ""
		if item.kind == heldSourceProfile {
			profileName = strings.Join(item.names, ", ")
		}
		items = append(items, contract.ConfigLayerDiagnosticPayload{
			Code:    contract.CodeConfigInvalid,
			Layer:   string(item.kind),
			Profile: profileName,
			Path:    item.path,
			Message: item.summary() + " " + item.message,
		})
	}
	return items
}

func (r *heldSourceReport) summary() string {
	names := strings.Join(r.names, ", ")
	switch r.kind {
	case heldSourceProject:
		return "CompozyOS holds back the project " + names +
			". Its published hooks, agents, skills and Loops stay, and the other projects work."
	case heldSourceProfile:
		return "CompozyOS holds back the profile " + names +
			". Its published agents and skills stay, and the other profiles work."
	case heldSourceUser:
		return "CompozyOS holds back the personal agents, skills and Loops. The published versions stay."
	case heldSourceExtension:
		return "CompozyOS leaves out resources of the extension " + names + ". The other extensions work."
	case heldSourceLoop:
		return "The Loop " + names + " does not load. Its published version stays."
	default:
		return "The " + strings.ReplaceAll(string(r.kind), "_", " ") + " " + names + " does not load."
	}
}

func (t *heldSourceTracker) snapshot() []heldSourceReport {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	reports, _ := t.reportsLocked()
	items := make([]heldSourceReport, 0, len(reports))
	for _, key := range slices.Sorted(maps.Keys(reports)) {
		items = append(items, *reports[key])
	}
	return items
}

func heldSourceMessage(err error) string {
	if err == nil {
		return ""
	}
	// A parse error can quote the file, and the file can contain a secret.
	return strings.TrimSpace(diagnostics.RedactAndBound(err.Error(), heldSourceMessageBytes))
}

// isIn reports whether the same item is still held, also when its cause is a different one now.
func (r *heldSourceReport) isIn(reports map[string]*heldSourceReport) bool {
	for _, other := range reports {
		if other.kind == r.kind && other.path == r.path && (r.path != "" || other.message == r.message) {
			return true
		}
	}
	return false
}

// reportsLocked joins the items of all publishers. Several publishers read the same project, and each
// one describes the problem in its own words. The project has one entry with the first description,
// and the second result has the key of every description.
func (t *heldSourceTracker) reportsLocked() (map[string]*heldSourceReport, map[string]struct{}) {
	reports := make(map[string]*heldSourceReport)
	described := make(map[string]struct{})
	shown := make(map[string]string)
	for _, publisher := range slices.Sorted(maps.Keys(t.byPublisher)) {
		held := t.byPublisher[publisher]
		for idx := range held {
			source := &held[idx]
			key := source.reportKey()
			described[key] = struct{}{}
			if source.path != "" {
				item := string(source.kind) + "\x00" + source.path
				if first, known := shown[item]; known && first != key {
					continue
				}
				shown[item] = key
			}
			item, known := reports[key]
			if !known {
				item = &heldSourceReport{kind: source.kind, path: source.path, message: source.message}
				reports[key] = item
			}
			if source.name != "" && !slices.Contains(item.names, source.name) {
				item.names = append(item.names, source.name)
			}
			for _, path := range source.files {
				if !slices.Contains(item.files, path) {
					item.files = append(item.files, path)
				}
			}
		}
	}
	return reports, described
}
