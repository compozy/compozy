package daemon

import (
	"context"
	"errors"
	"sync"
)

const spawnReaperConcurrency = 4

func (r *spawnReaper) reapBatch(ctx context.Context, candidates []spawnReapCandidate) (spawnReaperReport, error) {
	results := make([]spawnReaperReport, len(candidates))
	errs := make([]error, len(candidates))
	var workers sync.WaitGroup
	for index := range min(len(candidates), spawnReaperConcurrency) {
		workers.Go(func() {
			for i := index; i < len(candidates); i += spawnReaperConcurrency {
				if err := ctx.Err(); err != nil {
					errs[i] = err
					return
				}
				errs[i] = r.reap(ctx, candidates[i], &results[i])
			}
		})
	}
	workers.Wait()
	report := spawnReaperReport{Checked: len(candidates)}
	for _, result := range results {
		report.Reaped += result.Reaped
		report.ReleasedLeases += result.ReleasedLeases
		report.TTLExpired += result.TTLExpired
		report.ParentStopped += result.ParentStopped
		report.Orphaned += result.Orphaned
	}
	return report, errors.Join(errs...)
}
