package profile

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/vault"
)

const defaultProfileID = "00000000000000000000000000"

// Event is the profile lifecycle payload persisted as an event summary and
// streamed to clients over the logs stream. The tags are load-bearing: the
// marshaled form lands in the public `content` field of every log event, so it
// follows the same snake_case shape as the rest of that wire.
type Event struct {
	Name                string `json:"name"`
	ProfileID           string `json:"profile_id"`
	ProfileName         string `json:"profile_name"`
	ProfileState        State  `json:"-"`
	PreviousProfileName string `json:"previous_profile_name,omitempty"`
	OperationID         string `json:"operation_id,omitempty"`
	Error               string `json:"error,omitempty"`
}

type EventRecorder interface{ RecordProfileEvent(Event) }

// PlacementCatalog reports extension resources that bind to one profile name.
type PlacementCatalog interface {
	PlacementsForProfile(context.Context, string) ([]PlacementRef, error)
}

// DesktopPartitionCatalog reports and removes the window arrangements one profile
// owns across every workspace. Desktops live outside the catalog database, so the
// count feeds the delete preview and the removal runs as a journaled finalize step.
type DesktopPartitionCatalog interface {
	CountDesktopPartitions(ctx context.Context, profileID string) (int, error)
	PurgeDesktopPartitions(ctx context.Context, profileID string) error
}

type AutomationReconciler interface {
	ReconcileProfileAutomations(ctx context.Context, profileID string) error
}

type Manager struct {
	userJournal   UserJournalRemover
	userArtifacts UserToolArtifactRemover
	automations   AutomationReconciler
	store         *globaldb.GlobalDB
	home          compozyconfig.HomePaths
	now           func() time.Time
	entropy       io.Reader
	logger        *slog.Logger
	events        EventRecorder
	placements    PlacementCatalog
	desktops      DesktopPartitionCatalog
	selections    *selectionStore
	vaultRefs     *vault.ProfileRefRewriter
	opMu          sync.Mutex
	// nameMu coordinates the remembered profile's name with the directory a rename moves.
	// The profile's config layer lives in that directory, so a read that saw the new name
	// before the move would read an empty layer and keep it. The read side spans the whole
	// resolution — the name, the reserving operation and the layer's location — so a read
	// never pairs a new name with a stale operation or a missing directory. The name lookup
	// takes the read side, so concurrent reads stay parallel, and a rename takes the write
	// side across the database update and the move, so no read observes the window between
	// them.
	//
	// The lock order is opMu then nameMu. A reader holds nameMu alone: taking opMu under
	// nameMu would invert the order and deadlock against Rename.
	nameMu sync.RWMutex
	// renameWindowHook runs inside the rename's locked window, after the database carries the
	// new name and before the directory moves. It exists so a test can observe that exact
	// window; production never sets it.
	renameWindowHook func()
}

type Option func(*Manager) error

func WithStore(store *globaldb.GlobalDB) Option {
	return func(m *Manager) error {
		if store == nil || store.DB() == nil {
			return errors.New("profile: global database is required")
		}
		m.store = store
		return nil
	}
}

func WithHomePaths(paths compozyconfig.HomePaths) Option {
	return func(m *Manager) error {
		if strings.TrimSpace(paths.ProfilesDir) == "" {
			return errors.New("profile: profiles directory is required")
		}
		m.home = paths
		return nil
	}
}

func WithClock(now func() time.Time) Option {
	return func(m *Manager) error {
		if now == nil {
			return errors.New("profile: clock is required")
		}
		m.now = now
		return nil
	}
}

func WithEntropy(entropy io.Reader) Option {
	return func(m *Manager) error {
		if entropy == nil {
			return errors.New("profile: entropy source is required")
		}
		m.entropy = entropy
		return nil
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(m *Manager) error {
		if logger == nil {
			return errors.New("profile: logger is required")
		}
		m.logger = logger
		return nil
	}
}

func WithEventRecorder(recorder EventRecorder) Option {
	return func(m *Manager) error {
		m.events = recorder
		return nil
	}
}

func WithPlacementCatalog(catalog PlacementCatalog) Option {
	return func(m *Manager) error {
		m.placements = catalog
		return nil
	}
}

func WithDesktopPartitionCatalog(catalog DesktopPartitionCatalog) Option {
	return func(m *Manager) error {
		m.desktops = catalog
		return nil
	}
}

func WithAutomationReconciler(reconciler AutomationReconciler) Option {
	return func(m *Manager) error {
		m.automations = reconciler
		return nil
	}
}

func NewManager(opts ...Option) (*Manager, error) {
	m := &Manager{
		now:     func() time.Time { return time.Now().UTC() },
		entropy: rand.Reader,
		logger:  slog.Default(),
	}
	for _, opt := range opts {
		if opt != nil {
			if err := opt(m); err != nil {
				return nil, err
			}
		}
	}
	if m.store == nil || m.store.DB() == nil {
		return nil, errors.New("profile: global database is required")
	}
	if strings.TrimSpace(m.home.ProfilesDir) == "" {
		return nil, errors.New("profile: profiles directory is required")
	}
	vaultRefs, err := vault.NewProfileRefRewriter(compozyconfig.NewVaultKeyProvider(m.home.HomeDir, nil))
	if err != nil {
		return nil, fmt.Errorf("profile: create vault ref rewriter: %w", err)
	}
	m.vaultRefs = vaultRefs
	m.selections = &selectionStore{manager: m}
	return m, nil
}

func (m *Manager) SelectionStore() SelectionStore { return m.selections }
