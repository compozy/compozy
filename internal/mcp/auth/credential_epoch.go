package auth

// CredentialEpoch identifies the committed grant. Renewals with the same scopes keep the epoch.
type CredentialEpoch struct {
	target     *targetMutationGeneration
	generation uint64
}

func (g *MutationGeneration) CredentialEpoch(target Target) (CredentialEpoch, error) {
	if g == nil {
		return CredentialEpoch{}, nil
	}
	entry, err := g.forTarget(target)
	if err != nil {
		return CredentialEpoch{}, err
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return CredentialEpoch{entry, entry.grant}, nil
}

func (e CredentialEpoch) Generation() uint64 { return e.generation }

// AfterRefresh accepts only the direct successor that this renewal committed for the same target.
// A status read after waiting for another caller never conveys that caller's grant.
func (e CredentialEpoch) AfterRefresh(status Status) (CredentialEpoch, error) {
	next := status.replacementEpoch
	if e.target != nil && next.target != nil {
		if next.target != e.target || next.generation != e.generation+1 {
			return e, ErrTokenMutationStale
		}
		e = next
	}
	unlock, current := e.LockCurrent()
	if !current {
		return e, ErrTokenMutationStale
	}
	unlock()
	return e, nil
}

// LockCurrent takes the target lock before a discovery table or session pool lock.
func (e CredentialEpoch) LockCurrent() (func(), bool) {
	if e.target == nil {
		return func() {}, true
	}
	e.target.mu.Lock()
	if e.target.grant != e.generation {
		e.target.mu.Unlock()
		return nil, false
	}
	return e.target.mu.Unlock, true
}

// SetCredentialHooks connects the daemon caches before the authorization workers start.
func (g *MutationGeneration) SetCredentialHooks(before, after func(Target)) {
	g.beforeReplacement = before
	g.afterReplacement = after
}

func (g *MutationGeneration) beforeGrantChange(target Target) {
	if g.beforeReplacement != nil {
		g.beforeReplacement(target.Normalize())
	}
}

func (g *MutationGeneration) grantChanged(target Target, entry *targetMutationGeneration) {
	entry.grant++
	if g.afterReplacement != nil {
		g.afterReplacement(target.Normalize())
	}
}

func (g *MutationGeneration) deleteGrant(target Target, commit func() error) error {
	entry, err := g.forTarget(target)
	if err != nil {
		return err
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	g.beforeGrantChange(target)
	if err := commit(); err != nil {
		return err
	}
	entry.value++
	entry.revision++
	entry.credentialRevision++
	entry.remoteRejected = false
	entry.refreshFailure = nil
	g.revision.Add(1)
	g.grantChanged(target, entry)
	return nil
}
