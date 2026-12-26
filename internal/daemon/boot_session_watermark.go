package daemon

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
)

// Increase bootSessionCheckVersion when UpgradeSessionDatabase or boot repair changes its checks.
// A build that changes neither the checks nor the schema or projection can reuse the same proof.
const bootSessionCheckVersion = 1

const bootSessionWatermarkFile = "boot-session-watermarks.json"

// bootSessionWatermark is the durable proof that one retained session needs no boot work while
// its files carry the same evidence (store.FileStamp: size, modification time, inode identity
// and change time, and the database header digest): Verified covers the events database upgrade and owner check,
// Settled covers the restart capture and history repair pass, RewindClear covers the read that
// found no conversation rewind waiting for recovery, and RestartSettled covers the read that found no
// interrupted turn waiting for its continuation.
type bootSessionWatermark struct {
	Files    store.SessionFilesStamp `json:"files"`
	Verified bool                    `json:"verified"`
	Settled  bool                    `json:"settled"`
	// RewindClear is a claim about a receipt in the events database, so a commit of one ends it.
	RewindClear bool `json:"rewind_clear"`
	// RestartSettled is a claim about the restart events of that database, so a commit of one ends it.
	RestartSettled bool `json:"restart_settled"`
	// recent marks files that were modified just before they were stamped, which every schema
	// upgrade does. The proof holds only after a later stamp of the settled files is equal.
	recent bool
}

// bootSessionWatermarks carries proofs from the previous boot and collects this boot's. A proof
// is only ever written after the work it stands for succeeded, and only ever honored when the
// session's files, verification rules, projection and embedded schema head all match. A file whose
// identity cannot be established, and everything else, takes the full path. A nil receiver disables the optimization.
type bootSessionWatermarks struct {
	path        string
	profile     string
	sessionsDir string

	mu       sync.Mutex
	previous map[string]bootSessionWatermark
	next     map[string]bootSessionWatermark
}

func loadBootSessionWatermarks(
	homePaths compozyconfig.HomePaths,
	logger *slog.Logger,
) *bootSessionWatermarks {
	homeDir := strings.TrimSpace(homePaths.HomeDir)
	sessionsDir := strings.TrimSpace(homePaths.SessionsDir)
	if homeDir == "" || sessionsDir == "" {
		return nil
	}
	head, err := store.MigrationStreamHead(sessiondb.MigrationStream())
	if err != nil {
		logger.Warn("daemon: boot session watermarks disabled", "error", err)
		return nil
	}
	path := filepath.Join(homeDir, bootSessionWatermarkFile)
	profile := bootSessionProfile(bootSessionCheckVersion, transcript.ProjectionVersion, head)
	return &bootSessionWatermarks{
		path:        path,
		profile:     profile,
		sessionsDir: sessionsDir,
		previous:    store.ReadBootWatermarks[bootSessionWatermark](path, profile),
		next:        make(map[string]bootSessionWatermark),
	}
}

func bootSessionProfile(checkVersion, projectionVersion int, head string) string {
	return fmt.Sprintf("session-check:%d|projection:%d|%s", checkVersion, projectionVersion, head)
}

func (w *bootSessionWatermarks) stamp(sessionID string) (store.SessionFilesStamp, bool) {
	stamp, found, err := store.StatSessionFiles(filepath.Join(w.sessionsDir, sessionID))
	if err != nil || !found {
		return store.SessionFilesStamp{}, false
	}
	return stamp, true
}

// verified reports whether the previous boot's proof still covers the session's files. A proof
// that still holds is carried into this boot's index.
func (w *bootSessionWatermarks) verified(sessionID string) bool {
	if w == nil {
		return false
	}
	proof, ok := w.previous[sessionID]
	if !ok || !proof.Verified {
		return false
	}
	stamp, found := w.stamp(sessionID)
	if !found || !proof.Files.Equal(stamp) {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.next[sessionID] = proof
	return true
}

// recordVerified stamps a session whose database this boot just verified or upgraded. Files
// modified too recently for their timestamps to be trusted are stamped again before any use.
func (w *bootSessionWatermarks) recordVerified(sessionID string) {
	if w == nil {
		return
	}
	stamp, found := w.stamp(sessionID)
	w.mu.Lock()
	defer w.mu.Unlock()
	if !found {
		delete(w.next, sessionID)
		return
	}
	w.next[sessionID] = bootSessionWatermark{
		Files: stamp, Verified: true, recent: !stamp.Settled(time.Now()),
	}
}

// settled reports whether restart capture and history repair already proved to be a no-op for
// the session's current files.
func (w *bootSessionWatermarks) settled(sessionID string) bool {
	proof, ok := w.current(sessionID)
	return ok && proof.Settled
}

// rewindClear reports whether the session's current files were read and hold no rewind that waits
// for recovery.
func (w *bootSessionWatermarks) rewindClear(sessionID string) bool {
	proof, ok := w.current(sessionID)
	return ok && proof.RewindClear
}

// restartSettled reports whether the session's current files were read and hold no interrupted turn
// that waits for its continuation.
func (w *bootSessionWatermarks) restartSettled(sessionID string) bool {
	proof, ok := w.current(sessionID)
	return ok && proof.RestartSettled
}

// current returns this boot's proof while it still covers the session's files.
func (w *bootSessionWatermarks) current(sessionID string) (bootSessionWatermark, bool) {
	if w == nil {
		return bootSessionWatermark{}, false
	}
	stamp, found := w.stamp(sessionID)
	if !found {
		return bootSessionWatermark{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	proof, ok := w.next[sessionID]
	if !ok || !proof.Files.Equal(stamp) || (proof.recent && !stamp.Settled(time.Now())) {
		return bootSessionWatermark{}, false
	}
	// The caller gets a proof of settled files. The stored one stays recent until a save writes it.
	proof.recent = false
	return proof, true
}

// recordRecoveryReads adds the claims of the reads that ran after before was taken. Files that
// changed since then leave the session for the full recovery reads.
func (w *bootSessionWatermarks) recordRecoveryReads(
	sessionID string, before store.SessionFilesStamp, rewindClear, restartSettled bool,
) {
	w.mu.Lock()
	defer w.mu.Unlock()
	proof, ok := w.next[sessionID]
	if !ok || !proof.Files.Equal(before) {
		return
	}
	proof.RewindClear, proof.RestartSettled = rewindClear, restartSettled
	w.next[sessionID] = proof
}

// recordSettled marks a session whose restart capture and history repair pass completed without
// changing its files. A pass that wrote anything leaves the session for the next boot to verify.
func (w *bootSessionWatermarks) recordSettled(sessionID string) {
	if w == nil {
		return
	}
	stamp, found := w.stamp(sessionID)
	w.mu.Lock()
	defer w.mu.Unlock()
	proof, ok := w.next[sessionID]
	if !ok || !found || !proof.Files.Equal(stamp) {
		return
	}
	proof.Settled = true
	w.next[sessionID] = proof
}

// recentSessions returns the sessions whose proofs wait for their files to settle.
func (w *bootSessionWatermarks) recentSessions() []string {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	ids := make([]string, 0)
	for id, proof := range w.next {
		if proof.recent {
			ids = append(ids, id)
		}
	}
	return ids
}

// settleRecent stamps the recent files again.
func (w *bootSessionWatermarks) settleRecent() {
	var group sync.WaitGroup
	slots := make(chan struct{}, bootSessionWorkers)
	for _, id := range w.recentSessions() {
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			w.settle(id)
		})
	}
	group.Wait()
}

// settle ends a recent proof whose files changed, and makes it ready to store when its unchanged
// files are now settled.
func (w *bootSessionWatermarks) settle(sessionID string) {
	stamp, found := w.stamp(sessionID)
	w.mu.Lock()
	defer w.mu.Unlock()
	proof, ok := w.next[sessionID]
	switch {
	case !ok || !proof.recent:
	case !found || !proof.Files.Equal(stamp):
		delete(w.next, sessionID)
	case stamp.Settled(time.Now()):
		proof.recent = false
		w.next[sessionID] = proof
	}
}

// save persists this boot's proofs. A failed write only costs the next boot its shortcuts, and a
// proof of files that are still too recent stays in memory for a later save.
func (w *bootSessionWatermarks) save(logger *slog.Logger) {
	if w == nil {
		return
	}
	w.settleRecent()

	w.mu.Lock()
	defer w.mu.Unlock()
	entries := make(map[string]bootSessionWatermark, len(w.next))
	for id, proof := range w.next {
		if !proof.recent {
			entries[id] = proof
		}
	}
	if err := store.WriteBootWatermarks(w.path, w.profile, entries); err != nil {
		logger.Warn("daemon: persist boot session watermarks failed", "error", err)
	}
}

// bootSessionRewrite carries the proof of one session across maintenance that rewrites its
// database without a change of content. The maintenance calls began and ended while no other work
// in this process can open the database. It does not call ended after a failed step, for example when
// another program wrote. The proof then keeps the old files and ends if they changed.
type bootSessionRewrite struct {
	watermarks *bootSessionWatermarks
	sessionID  string
	proof      bootSessionWatermark
	started    bool
	valid      bool
}

func (w *bootSessionWatermarks) rewrite(sessionID string) *bootSessionRewrite {
	return &bootSessionRewrite{watermarks: w, sessionID: sessionID}
}

// began keeps the proof only if nothing changed the files since the proof was made.
func (r *bootSessionRewrite) began() {
	if !r.started {
		r.started = true
		r.proof, r.valid = r.watermarks.current(r.sessionID)
		return
	}
	if r.valid {
		stamp, found := r.watermarks.stamp(r.sessionID)
		r.valid = found && r.proof.Files.Equal(stamp)
	}
}

func (r *bootSessionRewrite) ended() {
	if r.valid {
		r.proof.Files, r.valid = r.watermarks.stamp(r.sessionID)
	}
}

// recordRewritten stores the proofs whose files did not change after the maintenance, and returns
// those whose files are still too recent to be trusted.
func (w *bootSessionWatermarks) recordRewritten(rewrites []*bootSessionRewrite) (unsettled []*bootSessionRewrite) {
	if w == nil {
		return nil
	}
	for _, rewrite := range rewrites {
		stamp, found := w.stamp(rewrite.sessionID)
		if !rewrite.valid || !found || !rewrite.proof.Files.Equal(stamp) {
			continue
		}
		if !stamp.Settled(time.Now()) {
			unsettled = append(unsettled, rewrite)
			continue
		}
		w.mu.Lock()
		w.next[rewrite.sessionID] = rewrite.proof
		w.mu.Unlock()
	}
	return unsettled
}
