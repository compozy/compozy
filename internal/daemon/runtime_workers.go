package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/instancemove"

	"github.com/compozy/compozy/internal/firsttask"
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
	instanceMoves         *instancemove.Coordinator
	moveReconnect         chan struct{}
	firstTasks            *firsttask.Service
	routineSuggestions    *retention.PeriodicWorker
	memoryUpkeep          *memoryUpkeep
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
	providerProxy         *ownedWorkerGroup
	providerAuthStartup   *ownedWorkerGroup
	mcpDeclarations       *ownedWorkerGroup
	mcpAuthRenewal        *ownedWorkerGroup
	mcpStatusRefresh      *ownedWorkerGroup
	terminalWindows       *ownedWorkerGroup
	archivedTerminals     *ownedWorkerGroup
	nativeAppActivity     *ownedWorkerGroup
	credentials           *ownedWorkerGroup
	sessionMoves          *ownedWorkerGroup
	sessionStorage        *ownedWorkerGroup

	closeCredentialSources func()
}

func (w daemonRuntimeWorkers) stop(workers *workerShutdown) {
	workers.owned("daemon: stop desktop app activity", nativeAppActivityLabel, w.nativeAppActivity)
	workers.owned("daemon: release idle sleep assertion", "keep awake", w.keepAwake)
	workers.owned("daemon: stop MCP status refresh", mcpStatusRefreshLabel, w.mcpStatusRefresh)
	workers.owned("daemon: stop session storage conversion", sessionStorageWorkerLabel, w.sessionStorage)
	workers.run("daemon: stop account services", w.closeAccountServices)
	workers.owned("daemon: stop terminal window retirement", "terminal window retirement", w.terminalWindows)
	workers.owned("daemon: stop archived session terminals", archivedTerminalsLabel, w.archivedTerminals)
	workers.owned("daemon: stop MCP declarations watcher", mcpDeclarationWatcherLabel, w.mcpDeclarations)
	if w.firstTasks != nil {
		workers.run("daemon: stop first tasks", w.firstTasks.Shutdown)
	}
	if w.routineSuggestions != nil {
		workers.run("daemon: stop routine suggestions", w.routineSuggestions.Shutdown)
	}
	if w.memoryUpkeep != nil {
		workers.owned("daemon: stop memory upkeep", "memory upkeep", w.memoryUpkeep.workers)
	}
	if w.proactiveChecks != nil {
		workers.run("daemon: shutdown proactive checks", w.proactiveChecks.Shutdown)
	}
	if w.loopMaintenance != nil {
		workers.run("daemon: shutdown Loop maintenance", w.loopMaintenance.Shutdown)
	}
	workers.owned("daemon: stop managed delivery recovery", managedDeliveryRecoveryLabel, w.managedDeliveries)
	workers.owned("daemon: stop provider proxy poller", providerProxyWorkerLabel, w.providerProxy)
	workers.owned("daemon: stop provider sign-in check", providerAuthStartupLabel, w.providerAuthStartup)
	if w.instanceMaintenance != nil {
		workers.run("daemon: shutdown instance maintenance", w.instanceMaintenance.Shutdown)
	}
	if w.replacementStops != nil {
		workers.run("daemon: stop replacement settlement", w.replacementStops.Shutdown)
	}
	if w.checkpoints != nil {
		workers.run("daemon: shutdown checkpoint retention", w.checkpoints.Shutdown)
	}
	if w.supervision != nil {
		workers.run("daemon: shutdown supervision", w.supervision.Shutdown)
	}
	if w.loopReconciler != nil {
		workers.run("daemon: shutdown Loop reconciler", w.loopReconciler.Shutdown)
	}

	if w.autoTitle != nil {
		workers.run("daemon: shutdown automatic title runtime", w.autoTitle.Shutdown)
	}
	if w.runtimeMemory != nil {
		workers.run("daemon: shutdown runtime memory monitor", w.runtimeMemory.Shutdown)
	}
	if w.hostLoad != nil {
		workers.run("daemon: shutdown host load monitor", w.hostLoad.Shutdown)
	}
	if w.terminalFiles != nil {
		workers.run("daemon: shutdown terminal file retention", w.terminalFiles.Shutdown)
	}
	if w.toolArtifacts != nil {
		workers.run("daemon: shutdown tool artifact retention", w.toolArtifacts.Shutdown)
	}
	if w.sessionAttachments != nil {
		workers.run("daemon: shutdown session attachment retention", w.sessionAttachments.Shutdown)
	}
	if w.crashBundles != nil {
		workers.run("daemon: shutdown crash bundle retention", w.crashBundles.Shutdown)
	}
	if w.authoredHeartbeatWake != nil {
		workers.run("daemon: shutdown API heartbeat wake prompter", w.authoredHeartbeatWake.shutdown)
	}
}

// The device registry and remote host use the account identity until they stop.
func (w daemonRuntimeWorkers) closeAccountServices(ctx context.Context) error {
	consumers := workerShutdown{ctx: ctx}
	consumers.owned("stop session move recovery", "session moves", w.sessionMoves)
	consumers.owned("stop sign-in recovery", "sign-in recovery", w.signInRecovery)
	consumers.owned("stop phone notifications", mobilePushWorkerLabel, w.pushWorker)
	var errs []error
	consumers.wait(&errs)

	if w.instanceMoves != nil {
		w.instanceMoves.Close()
	}
	if w.computers != nil {
		w.computers.Close()
	}
	if w.remote != nil {
		w.remote.Close()
	}
	if w.account != nil {
		w.account.Close()
	}
	return errors.Join(errs...)
}
