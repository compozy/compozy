package cases

import "errors"

var ErrKeyConflict = errors.New("case_key_conflict")

type CaseRef struct {
	ID string
}

type Decision struct {
	CaseID         string
	Create         bool
	AttachExplicit bool
}

func ResolveIdentity(byExplicit, bySignal *CaseRef) (Decision, error) {
	if bySignal != nil {
		decision := Decision{CaseID: bySignal.ID, AttachExplicit: byExplicit == nil}
		if byExplicit != nil && byExplicit.ID != bySignal.ID {
			return decision, ErrKeyConflict
		}
		return decision, nil
	}
	if byExplicit != nil {
		return Decision{CaseID: byExplicit.ID}, nil
	}
	return Decision{Create: true, AttachExplicit: true}, nil
}
