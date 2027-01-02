package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/store/sessionrows"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/vault"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

type repoBase struct {
	operations  *OperationRepo
	db          *sql.DB
	readDB      *sql.DB
	queries     *sqlcgen.Queries
	readQueries *sqlcgen.Queries
	// readStatements is owned and closed by GlobalDB; nil reads go unprepared.
	readStatements    *readStatementCache
	background        *store.BackgroundWriter
	telemetry         *telemetrydb.Store
	sessionPurgeMu    sync.Mutex
	sessionPurgeAfter string
	healthBuffer      *sessionHealthBuffer
	path              string
	now               func() time.Time
	closed            *atomic.Int32
	executions        *LoopExecutionRepo
	sessions          *SessionRepo

	outboxSignals       *outboxSignalHub
	summaryPublications eventSummaryPublications
}

func newRepoBase(db, readDB *sql.DB, now func() time.Time, closed *atomic.Int32) *repoBase {
	return &repoBase{
		db:          db,
		readDB:      readDB,
		queries:     sqlcgen.New(db),
		readQueries: sqlcgen.New(readDB),
		now:         now,
		closed:      closed,

		outboxSignals: &outboxSignalHub{},
	}
}

func (r *repoBase) checkReady(ctx context.Context, action string) error {
	if r == nil || r.db == nil || r.queries == nil || r.closed == nil {
		return errors.New("store: repository is required")
	}
	if r.closed.Load() != 0 {
		return store.ErrClosed
	}
	if ctx == nil {
		return fmt.Errorf("store: %s context is required", action)
	}
	return nil
}

// queryRead runs structural dynamic read SQL through the shared statement cache.
func (r *repoBase) queryRead(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if r.readStatements == nil {
		return r.readDB.QueryContext(ctx, query, args...)
	}
	return r.readStatements.query(ctx, query, args...)
}

func (r *repoBase) writeBackground(
	ctx context.Context, operation string, fn func(context.Context, *store.WriteTx) error,
) error {
	if r.background == nil {
		return store.ExecuteWriteOperation(ctx, r.db, operation, fn)
	}
	return r.background.Submit(ctx, operation, fn)
}

type WorkspaceRepo struct {
	*repoBase
	generateID func() (string, error)
}
type AppMetadataRepo struct{ *repoBase }
type PermissionRepo struct{ *repoBase }
type SessionRepo struct {
	rowTracker *sessionrows.Tracker
	*repoBase
	unattendedTurnLimit atomic.Int64
	noticePolicy        atomic.Pointer[noticePolicy]
}
type LoopExecutionRepo struct {
	*repoBase
	newID              func(prefix string) (string, error)
	settlements        execution.SettlementTracker
	loops              *LoopRepo
	resultCache        *executionResultCache
	resultPrepareCount atomic.Int64
	resultStorageReads atomic.Int64
}

type SchedulerRepo struct{ *repoBase }
type AutomationRepo struct{ *repoBase }
type AccountRepo struct{ *repoBase }
type RemoteHostRepo struct{ *repoBase }
type ComputersRepo struct{ *repoBase }

type IngressRepo struct{ *repoBase }
type AppTokenRepo struct{ *repoBase }
type MigrationNoticeRepo struct{ *repoBase }

type LoopRepo struct {
	*repoBase
	watchEvents *WatchEventsRepo
	observe     *ObserveRepo
}
type GoalRepo struct{ *repoBase }
type HeartbeatRepo struct{ *repoBase }
type SoulRepo struct{ *repoBase }

type ModelCatalogRepo struct{ *repoBase }
type MarketplaceRepo struct{ *repoBase }
type SkillExposureRepo struct{ *repoBase }
type ObserveRepo struct {
	*repoBase
	tallies *eventSummaryTallies
	floors  eventSummaryFloors
}
type AttentionRepo struct{ *repoBase }
type ToolRuntimeRepo struct{ *repoBase }
type SessionProcessRepo struct{ *repoBase }
type SessionMonitorRepo struct{ *repoBase }
type VaultRepo struct {
	*repoBase
	keyProvider vault.KeyProvider
	versionMu   sync.Mutex
	refVersions map[string]uint64
}
type ExtensionEnvRepo struct{ *repoBase }
type ExtensionInputRepo struct{ *repoBase }
type ExtensionMCPRepo struct{ *repoBase }
type WatchEventsRepo struct {
	*repoBase
	openSessionEventMetadata store.SessionEventMetadataOpener
}
type DeadEntityRepo struct{ *repoBase }
type ApprovalGrantRepo struct {
	*repoBase
	checkInProjectionLimit int64
}
type ApprovalPendingRepo struct{ *repoBase }
type CmdPaletteRepo struct{ *repoBase }
type WorktreeRepo struct{ *repoBase }

func (g *GlobalDB) initializeRepositories(config *openConfig) {
	base := newRepoBase(g.db, g.readDB, func() time.Time { return g.now() }, &g.closed)
	base.path = g.path
	base.readStatements = g.readStatements
	base.background = g.background
	base.telemetry = g.telemetry
	if g.background != nil {
		base.healthBuffer = newSessionHealthBuffer(base, config.healthFlushInterval)
		g.healthBuffer = base.healthBuffer
	}
	g.WorkspaceRepo = &WorkspaceRepo{
		repoBase:   base,
		generateID: compozyworkspace.NewWorkspaceID,
	}
	g.AppMetadataRepo = &AppMetadataRepo{repoBase: base}
	g.PermissionRepo = &PermissionRepo{repoBase: base}
	g.SessionRepo = &SessionRepo{repoBase: base, rowTracker: config.rowTracker}
	g.unattendedTurnLimit.Store(300)
	base.sessions = g.SessionRepo
	executionRepo := &LoopExecutionRepo{
		repoBase:    base,
		newID:       store.NewID,
		resultCache: newExecutionResultCache(),
	}
	g.LoopExecutionRepo = executionRepo
	g.SchedulerRepo = &SchedulerRepo{repoBase: base}
	base.executions = executionRepo
	g.AutomationRepo = &AutomationRepo{repoBase: base}
	g.AccountRepo = &AccountRepo{repoBase: base}
	g.RemoteHostRepo = &RemoteHostRepo{repoBase: base}
	g.ComputersRepo = &ComputersRepo{repoBase: base}
	g.IngressRepo = &IngressRepo{repoBase: base}
	g.AppTokenRepo = &AppTokenRepo{repoBase: base}
	g.MigrationNoticeRepo = &MigrationNoticeRepo{repoBase: base}
	loopRepo := &LoopRepo{repoBase: base}
	g.LoopRepo = loopRepo
	g.GoalRepo = &GoalRepo{repoBase: base}
	g.HeartbeatRepo = &HeartbeatRepo{repoBase: base}
	g.SoulRepo = &SoulRepo{repoBase: base}
	g.ModelCatalogRepo = &ModelCatalogRepo{repoBase: base}
	g.MarketplaceRepo = &MarketplaceRepo{repoBase: base}
	g.SkillExposureRepo = &SkillExposureRepo{repoBase: base}
	g.ObserveRepo = &ObserveRepo{repoBase: base, tallies: newEventSummaryTallies()}
	g.NotificationRepo = &NotificationRepo{repoBase: base}
	g.AttentionRepo = &AttentionRepo{repoBase: base}
	g.ToolRuntimeRepo = &ToolRuntimeRepo{repoBase: base}
	g.SessionProcessRepo = &SessionProcessRepo{repoBase: base}
	g.SessionMonitorRepo = &SessionMonitorRepo{repoBase: base}
	g.VaultRepo = &VaultRepo{
		repoBase:    base,
		keyProvider: compozyconfig.NewVaultKeyProvider(filepath.Dir(g.path), lookupVaultEnv),
	}
	g.ExtensionEnvRepo = &ExtensionEnvRepo{repoBase: base}
	g.ExtensionInputs = &ExtensionInputRepo{repoBase: base}
	g.ExtensionMCP = &ExtensionMCPRepo{repoBase: base}
	g.WatchEventsRepo = &WatchEventsRepo{
		repoBase:                 base,
		openSessionEventMetadata: config.openSessionEventMetadata,
	}
	g.DeadEntityRepo = &DeadEntityRepo{repoBase: base}
	g.ApprovalGrantRepo = &ApprovalGrantRepo{repoBase: base, checkInProjectionLimit: checkInApprovalProjectionLimit}
	base.operations = &OperationRepo{repoBase: base}
	g.ApprovalPendingRepo = &ApprovalPendingRepo{repoBase: base}
	g.CmdPaletteRepo = &CmdPaletteRepo{repoBase: base}
	g.Worktrees = &WorktreeRepo{repoBase: base}
	loopRepo.watchEvents = g.WatchEventsRepo
	loopRepo.observe = g.ObserveRepo
	executionRepo.loops = loopRepo
}
