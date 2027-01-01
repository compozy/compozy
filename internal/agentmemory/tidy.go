package agentmemory

import (
	"context"
	"path/filepath"
	"slices"
	"time"
)

type Propose func(context.Context, Key, []Candidate) ([]Pair, error)

// Tidy does not hold a document lock while a provider reads the candidates.
func (s *Store) Tidy(ctx context.Context, key Key, now time.Time, propose Propose) error {
	if s.ledger == nil {
		return nil
	}
	doc, err := s.Read(key)
	if err != nil || len(doc.Entries) < 10 || !fits(doc.Content) {
		return err
	}
	previous, err := s.ledger.LastMemoryTidy(key)
	if err != nil || previous == doc.Digest {
		return err
	}
	var comparisonErr error
	plan := equalNotes(candidates(doc.Content))
	if propose != nil && len(plan.drops) < maxJoins {
		if inputs := plan.inputs(); len(inputs) > 1 {
			pairs, err := propose(ctx, key, inputs)
			if err != nil {
				comparisonErr = err
			} else {
				plan.accept(pairs)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return err
	}
	content, err := readFile(filepath.Join(dir, activeFile))
	if err != nil || digest(content) != doc.Digest {
		return err
	}
	if len(plan.drops) > 0 {
		content, err = s.merge(key, dir, content, plan)
		if err != nil {
			return err
		}
	}
	if comparisonErr != nil {
		return comparisonErr
	}
	// Leave excess equal notes eligible for the next daily pass.
	if len(plan.drops) == maxJoins {
		return s.ledger.SetMemoryTidy(key, doc.Digest, now.UnixMilli())
	}
	return s.ledger.SetMemoryTidy(key, digest(content), now.UnixMilli())
}

func (s *Store) merge(key Key, dir, content string, plan mergePlan) (string, error) {
	sources, err := s.sources(key)
	if err != nil {
		return "", err
	}
	r := Record{Author: daemon, Kind: kindMerge, Sources: newSources()}
	rows := lines(content)
	var kept, archived []string
	for i, line := range rows {
		target, drop := plan.drops[i+1]
		if !drop {
			kept = append(kept, line)
			continue
		}
		survivor := digest(rows[target-1])
		if !slices.Contains(r.Sources.Survivors, survivor) {
			r.Sources.Survivors = append(r.Sources.Survivors, survivor)
		}
		archived = append(archived, line)
		id := digest(line)
		if _, moved := r.Sources.Before[id]; !moved {
			r.Sources.move(sources, id, survivor)
		}
	}
	next := join(kept)
	return next, s.saveUpdate(key, dir, content, next, next, join(archived), &r)
}
