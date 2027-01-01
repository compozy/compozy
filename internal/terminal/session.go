package terminal

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/store"
	terminalvt "github.com/compozy/compozy/internal/terminal/vt"
)

type session struct {
	record             *Record
	restartEnded       atomic.Bool
	drainExpired       atomic.Bool
	secrets            atomic.Pointer[credentialFilter]
	stdin              *credentialDelivery
	manager            *Service
	ctx                context.Context
	cancel             context.CancelFunc
	proc               Proc
	monitorCommand     string
	filter             outputFilter
	ring               *Ring
	vt                 *terminalvt.Actor
	audit              *auditGate
	nonce              string
	profileName        string
	titlePinned        bool
	origin             Actor
	environmentRelease func()
	worktreeRelease    func()
	// runsCommand is true when the terminal runs a command instead of a shell.
	runsCommand bool
	// consumerOwned is true when the opener releases the terminal, as an ACP agent does on exit.
	consumerOwned bool
	// watched turns on after the opened event, so no activity event can precede it.
	watched atomic.Bool
	watch   activityWatch
	// eventMu orders catalog events with the exit. Take it before mu.
	eventMu sync.Mutex

	mu           sync.RWMutex
	info         Info
	activity     shellActivity
	lastActivity time.Time
	outputs      uint64
	outputAt     time.Time
	inputFloor   uint64
	runEndedAt   time.Time
	// endedRun is the last run of the owner session that ended. A late write must not bind it again.
	endedRun            PromptRunRef
	viewerLeftAt        time.Time
	idleProbeAt         time.Time
	revision            uint64
	revisionReady       chan struct{}
	readerEnded         bool
	reaping             bool
	exit                *Exit
	closeReason         string
	closeActor          Actor
	closedEmitted       bool
	vtCarry             []byte
	subscribers         map[uint64]*subscription
	deviceQueries       deviceQueryScanner
	deviceReplyOnce     sync.Once
	deviceReplies       chan struct{}
	nextSubID           uint64
	cols                uint16
	rows                uint16
	processRecord       processCheckpoint
	policy              Settings
	recordingMu         sync.Mutex
	recordingWG         sync.WaitGroup
	recordingSealed     bool
	recording           *activeRecording
	failedRecording     *activeRecording
	lifecycleMu         sync.Mutex
	inputMu             sync.Mutex
	markerMu            sync.Mutex
	finalizationMu      sync.Mutex
	journalClosePending bool
	streamMu            sync.Mutex
	captureMu           sync.Mutex
	capture             []byte
	captureBytes        int64
	captureTailStart    int
	captureTruncated    bool
	captureOutput       bool
	beforeExitPublish   func(context.Context, Info) error
	done                chan struct{}
	closeOnce           sync.Once
}

func newSession(
	parent context.Context,
	manager *Service,
	proc Proc,
	info Info,
	record *Record,
	origin Actor,
	settings Settings,
	nonce string,
	profileName string,
	cols uint16,
	rows uint16,
	titlePinned bool,
) *session {
	info.Run = max(1, info.Run)
	var base uint64
	if record != nil {
		base = record.SeqBase
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(store.WithoutMutationCommitGuard(parent)))
	item := &session{
		manager:       manager,
		ctx:           ctx,
		cancel:        cancel,
		proc:          proc,
		record:        record,
		ring:          newRingAt(settings.ScrollbackBytes, base),
		audit:         &auditGate{},
		nonce:         nonce,
		profileName:   profileName,
		titlePinned:   titlePinned,
		origin:        origin,
		info:          info,
		lastActivity:  manager.now(),
		outputAt:      manager.now(),
		policy:        settings,
		revisionReady: make(chan struct{}),
		subscribers:   make(map[uint64]*subscription),
		done:          make(chan struct{}),
		cols:          cols,
		rows:          rows,
	}
	item.filter = newOSCSecurityFilter(nonce, item.programTitleChanged)
	// Pipe commands have no screen, so they do not pay for an emulator and its parser buffer.
	if info.Mode != ModePipe {
		item.vt = terminalvt.New(int(cols), int(rows), item.ring.Snapshot)
	}
	return item
}

func (s *session) settings(ctx context.Context) Settings {
	s.mu.RLock()
	workspaceID := s.info.WS
	profileID := s.info.ProfileID
	current := s.policy
	s.mu.RUnlock()
	settings, err := s.manager.settings(ctx, workspaceID, profileID)
	validationErr := validateSettings(settings)
	if err != nil || validationErr != nil {
		s.manager.logger.Warn(
			"terminal: retain last valid settings",
			"terminal_id", s.info.ID,
			"error", errors.Join(err, validationErr),
		)
		return current
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policy = settings
	return s.policy
}

func (s *session) MarkerNonce() string { return s.nonce }

func (s *session) start() {
	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		s.readOutput()
	}()
	go s.waitProcess(outputDone)
}
