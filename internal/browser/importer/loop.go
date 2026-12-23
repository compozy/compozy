package importer

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
)

const syncInterval = 30 * time.Second

// syncMemory is what the loop knows about one active import. Only the loop uses it, so it needs no lock.
type syncMemory struct {
	// choice is the source and the sites that seen belongs to.
	choice browserdata.LoginImport
	seen   SourceState
	// failure is the last logged reason, so a keychain that stays locked writes one line and not one per check.
	failure browser.ErrorCode
}

// StartSync checks each active import at once and then every 30 seconds, until the service closes. The first
// check finds the changes that the source made while the daemon was not running. Call it one time.
func (s *Service) StartSync() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.workers.Go(s.syncLoop)
	}
}

func (s *Service) syncLoop() {
	ticker := time.NewTicker(syncInterval)
	defer ticker.Stop()
	known := make(map[string]*syncMemory)
	for s.ctx.Err() == nil {
		s.syncActive(s.ctx, known)
		select {
		case <-s.ctx.Done():
		case <-ticker.C:
		}
	}
}

// syncActive runs one check for each CompozyOS profile with an active sync.
func (s *Service) syncActive(ctx context.Context, known map[string]*syncMemory) {
	if !s.Enabled() {
		return
	}
	active, err := s.Records.ActiveLoginImports(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.warn(ctx, "Cannot list the active browser login imports.", err)
		}
		return
	}
	// A sync that starts again must compare with the stored records, not with an old check.
	maps.DeleteFunc(known, func(profileID string, _ *syncMemory) bool {
		return !slices.ContainsFunc(
			active,
			func(row browserdata.LoginImport) bool { return row.ProfileID == profileID },
		)
	})
	// The record key can come back after an unlock, and nobody else has to ask for it. A lost key pauses the rows.
	if len(active) == 0 || s.RecordKey.State(ctx) != browser.LoginKeyReady {
		return
	}
	for i := range active {
		s.syncProfile(ctx, active[i].ProfileID, known)
	}
}

func (s *Service) syncProfile(ctx context.Context, profileID string, known map[string]*syncMemory) {
	// An import, a removal and Allow sync read the source themselves. The next check continues after them.
	if s.busy() != nil {
		return
	}
	err := s.syncRow(ctx, profileID, known)
	if ctx.Err() != nil || errors.Is(err, errSyncEnded) {
		return
	}
	memory := known[profileID]
	if err == nil {
		if memory != nil {
			memory.failure = ""
		}
		return
	}
	code := publicFailure(err).Code
	if memory != nil {
		if memory.failure == code {
			return
		}
		memory.failure = code
	}
	s.warn(ctx, "The browser login sync will try again.", err)
}

func (s *Service) syncRow(ctx context.Context, profileID string, known map[string]*syncMemory) error {
	// The check of an earlier profile can take long, and an old row ends the check.
	row, err := s.Records.LoginImport(ctx, profileID)
	if err != nil {
		return err
	}
	memory := known[profileID]
	if memory == nil || !sameChoice(memory.choice, row) {
		stored, err := s.storedState(ctx, profileID)
		if err != nil {
			return err
		}
		memory = &syncMemory{choice: row, seen: stored}
		known[profileID] = memory
	}
	memory.seen, err = s.checkSync(ctx, row, memory.seen)
	return err
}

// sameChoice says if two rows read the same sites of the same source. A new choice covers sites whose changes the
// loop saw and did not copy.
func sameChoice(a, b browserdata.LoginImport) bool {
	return a.Source == b.Source && a.SourceProfile == b.SourceProfile && a.AllSites == b.AllSites &&
		slices.Equal(a.Sites, b.Sites)
}
