package agentmemory

import "github.com/compozy/compozy/internal/redact"

type MoveNotes struct {
	Active  string
	Archive string
}

func (s *Store) MoveNotes(key Key) (MoveNotes, error) {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return MoveNotes{}, err
	}
	current, err := readMemory(dir)
	if err != nil {
		return MoveNotes{}, err
	}
	return MoveNotes{Active: redact.String(current.active), Archive: redact.String(current.archive)}, nil
}

func (s *Store) MergeMoveNotes(key Key, incoming MoveNotes) error {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return err
	}
	old, err := readMemory(dir)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, line := range append(lines(old.active), lines(old.archive)...) {
		seen[digest(line)] = true
	}
	merge := func(existing, content string) string {
		out := lines(existing)
		for _, line := range lines(content) {
			id := digest(line)
			if !seen[id] && line != "" {
				out = append(out, line)
				seen[id] = true
			}
		}
		return join(out)
	}
	active := merge(old.active, incoming.Active)
	keep, overflow, err := Overflow(active)
	if err != nil {
		return err
	}
	archive := merge(old.archive, incoming.Archive)
	next := files{keep, join(append(lines(archive), lines(overflow)...))}
	return s.persist(
		key,
		dir,
		old,
		next,
		&Record{Author: operator, Kind: kindAdd, Sources: newSources()},
	)
}
