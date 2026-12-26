package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/heartbeat"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/retention"

	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type daemonRuntimeWorkers struct {
	keepAwake             *ownedWorkerGroup
	account               *account.Service
	signInRecovery        *ownedWorkerGroup
	cloud                 *cloudclient.Client
	remote                *remotehost.Host
	push                  *mobilepush.Emitter
	pushWorker            *ownedWorkerGroup
	computers             *computers.Registry
	proactiveChecks       *heartbeat.CheckService
	loopMaintenance       *loopMaintenanceWorker
	instanceMaintenance   *retention.PeriodicWorker
	checkpoints           *retention.PeriodicWorker
	supervision           *retention.PeriodicWorker
	replacementStops      *retention.PeriodicWorker
	autoTitle             *autoTitleRuntime
	runtimeMemory         *runtimeMemoryMonitor
	hostLoad              *admission.LoadMonitor
	terminalFiles         *retention.PeriodicWorker
	toolArtifacts         *toolspkg.ToolArtifactSweeper
	sessionAttachments    *attachmentspkg.Sweeper
	crashBundles          *retention.PeriodicWorker
	authoredHeartbeatWake *apiHeartbeatWakePrompter
	loopReconciler        *loopReconcilerRuntime
	monitorWaits          *monitorWaitRunner
	managedDeliveries     *ownedWorkerGroup
	providerAuthStartup   *ownedWorkerGroup
	mcpDeclarations       *ownedWorkerGroup
	mcpAuthRenewal        *ownedWorkerGroup
	mcpStatusRefresh      *ownedWorkerGroup
	terminalWindows       *ownedWorkerGroup
	archivedTerminals     *ownedWorkerGroup
	credentials           *ownedWorkerGroup
	sessionMoves          *ownedWorkerGroup
	sessionStorage        *ownedWorkerGroup

	closeCredentialSources func()
}

func (w daemonRuntimeWorkers) shutdown(ctx context.Context, errs *[]error) {
	appendWrappedError(errs, "daemon: stop credential worker", stopOwnedWorker(ctx, "credentials", w.credentials))
	if w.closeCredentialSources != nil {
		w.closeCredentialSources()
	}
	appendWrappedError(errs, "daemon: release idle sleep assertion", stopOwnedWorker(ctx, "keep awake", w.keepAwake))
	appendWrappedError(errs, "daemon: stop MCP status refresh",
		stopOwnedWorker(ctx, mcpStatusRefreshLabel, w.mcpStatusRefresh))
	appendWrappedError(errs, "daemon: stop session storage conversion",
		stopOwnedWorker(ctx, sessionStorageWorkerLabel, w.sessionStorage))
	appendWrappedError(
		errs,
		"daemon: stop session move recovery",
		stopOwnedWorker(ctx, "session moves", w.sessionMoves),
	)
	appendWrappedError(errs, "daemon: stop sign-in recovery",
		stopOwnedWorker(ctx, "sign-in recovery", w.signInRecovery))
	if w.computers != nil {
		w.computers.Close()
	}
	appendWrappedError(errs, "daemon: stop phone notifications",
		stopOwnedWorker(ctx, mobilePushWorkerLabel, w.pushWorker))
	if w.remote != nil {
		w.remote.Close()
	}
	if w.account != nil {
		w.account.Close()
	}
	appendWrappedError(errs, "daemon: stop terminal window retirement",
		stopOwnedWorker(ctx, "terminal window retirement", w.terminalWindows))
	appendWrappedError(errs, "daemon: stop archived session terminals",
		stopOwnedWorker(ctx, archivedTerminalsLabel, w.archivedTerminals))
	appendWrappedError(errs, "daemon: stop MCP declarations watcher",
		stopOwnedWorker(ctx, mcpDeclarationWatcherLabel, w.mcpDeclarations))
	if w.proactiveChecks != nil {
		appendWrappedError(errs, "daemon: shutdown proactive checks", w.proactiveChecks.Shutdown(ctx))
	}
	if w.loopMaintenance != nil {
		appendWrappedError(errs, "daemon: shutdown Loop maintenance", w.loopMaintenance.Shutdown(ctx))
	}
	appendWrappedError(errs, "daemon: stop managed delivery recovery",
		stopOwnedWorker(ctx, managedDeliveryRecoveryLabel, w.managedDeliveries))
	appendWrappedError(errs, "daemon: stop provider sign-in check",
		stopOwnedWorker(ctx, providerAuthStartupLabel, w.providerAuthStartup))
	if w.instanceMaintenance != nil {
		appendWrappedError(errs, "daemon: shutdown instance maintenance", w.instanceMaintenance.Shutdown(ctx))
	}
	if w.replacementStops != nil {
		appendWrappedError(errs, "daemon: stop replacement settlement", w.replacementStops.Shutdown(ctx))
	}
	if w.checkpoints != nil {
		appendWrappedError(errs, "daemon: shutdown checkpoint retention", w.checkpoints.Shutdown(ctx))
	}
	if w.supervision != nil {
		appendWrappedError(errs, "daemon: shutdown supervision", w.supervision.Shutdown(ctx))
	}
	if w.loopReconciler != nil {
		appendWrappedError(errs, "daemon: shutdown Loop reconciler", w.loopReconciler.Shutdown(ctx))
	}
	if w.monitorWaits != nil {
		appendWrappedError(errs, "daemon: shutdown monitor waits", w.monitorWaits.Shutdown(ctx))
	}
	w.shutdownObservability(ctx, errs)
}

// shutdownObservability stops the observability and retention workers that drain
// last, after the state-owning services above have settled.
func (w daemonRuntimeWorkers) shutdownObservability(ctx context.Context, errs *[]error) {
	if w.autoTitle != nil {
		appendWrappedError(
			errs,
			"daemon: shutdown automatic title runtime",
			w.autoTitle.Shutdown(ctx),
		)
	}
	if w.runtimeMemory != nil {
		appendWrappedError(
			errs,
			"daemon: shutdown runtime memory monitor",
			w.runtimeMemory.Shutdown(ctx),
		)
	}
	if w.hostLoad != nil {
		appendWrappedError(errs, "daemon: shutdown host load monitor", w.hostLoad.Shutdown(ctx))
	}
	if w.terminalFiles != nil {
		appendWrappedError(errs, "daemon: shutdown terminal file retention", w.terminalFiles.Shutdown(ctx))
	}
	if w.toolArtifacts != nil {
		appendWrappedError(
			errs,
			"daemon: shutdown tool artifact retention",
			w.toolArtifacts.Shutdown(ctx),
		)
	}
	if w.sessionAttachments != nil {
		appendWrappedError(
			errs,
			"daemon: shutdown session attachment retention",
			w.sessionAttachments.Shutdown(ctx),
		)
	}
	if w.crashBundles != nil {
		appendWrappedError(errs, "daemon: shutdown crash bundle retention", w.crashBundles.Shutdown(ctx))
	}
	if w.authoredHeartbeatWake != nil {
		appendWrappedError(
			errs,
			"daemon: shutdown API heartbeat wake prompter",
			w.authoredHeartbeatWake.shutdown(ctx),
		)
	}
}
