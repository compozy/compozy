package redact

import "maps"

// SecretHold retains registrations, including short requests, until a file sweep consumes them.
// The registry lock protects the hold. The caller serializes sweeps and checks of the files.
type SecretHold struct {
	values map[string]secretRegistration
	dirty  bool
}

func HoldRegisteredSecrets() *SecretHold {
	r := dynamicSecrets
	r.mu.Lock()
	defer r.mu.Unlock()
	h := &SecretHold{values: maps.Clone(r.values), dirty: true}
	if r.holds == nil {
		r.holds = make(map[*SecretHold]struct{})
	}
	r.holds[h] = struct{}{}
	return h
}

func (h *SecretHold) Dirty() bool {
	dynamicSecrets.mu.Lock()
	defer dynamicSecrets.mu.Unlock()
	return h.dirty
}

// Snapshot includes both active registrations and values released since the previous sweep.
func (h *SecretHold) Snapshot() *SecretSnapshot {
	dynamicSecrets.mu.Lock()
	values := maps.Clone(h.values)
	dynamicSecrets.mu.Unlock()
	return heldSnapshot(values)
}

// Sweep starts a new window. The caller must check every file against the returned snapshot.
func (h *SecretHold) Sweep(final bool) *SecretSnapshot {
	r := dynamicSecrets
	r.mu.Lock()
	values := h.values
	h.dirty = false
	if final {
		delete(r.holds, h)
		h.values = nil
	} else {
		h.values = maps.Clone(r.values)
	}
	r.mu.Unlock()
	return heldSnapshot(values)
}

func heldSnapshot(values map[string]secretRegistration) *SecretSnapshot {
	r := &dynamicSecretRegistry{values: values}
	r.storeSnapshotLocked()
	return r.snapshot.Load()
}
