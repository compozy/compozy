package browser

import (
	"context"
	"slices"
	"testing"
	"time"
)

type idleRecorder struct {
	tabs      []string
	processes []ProcessKey
	fail      bool
}

func (r *idleRecorder) CloseIdleTab(_ context.Context, id string) error {
	if r.fail {
		return context.Canceled
	}
	r.tabs = append(r.tabs, id)
	return nil
}

func (r *idleRecorder) CloseIdleProcess(_ context.Context, key ProcessKey) error {
	r.processes = append(r.processes, key)
	return nil
}

func TestIdleReaper(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should close only unpinned autonomous tabs and start the idle timer after the last lease",
		func(t *testing.T) {
			t.Parallel()
			for _, profile := range []string{"default", "incognito"} {
				rec := &idleRecorder{fail: true}
				r := NewIdleReaper(30*time.Minute, 5*time.Minute, rec)
				start := time.Unix(1, 0)
				key := ProcessKey{"a", "ws", profile}
				for _, id := range []string{"idle", "visible", "pinned", "operator"} {
					k := key
					if id == "visible" && profile == "incognito" {
						k.ProfileID = "b"
					}
					tab := IdleTab{
						TabID:        id,
						Process:      k,
						LastActivity: start,
						Viewed:       id == "visible",
						Pinned:       id == "pinned",
						Autonomous:   id != "operator",
					}
					requireOK(t, r.Track(tab))
					requireOK(t, r.Track(tab))
				}
				at := start.Add(30 * time.Minute)
				requireOK(t, r.Sweep(t.Context(), at.Add(-time.Second)))
				if r.Sweep(t.Context(), at) == nil {
					t.Fatal("lost close error")
				}
				rec.fail = false
				requireOK(t, r.Sweep(t.Context(), at))
				if !slices.Equal(rec.tabs, []string{"idle"}) {
					t.Fatal(rec.tabs)
				}
				r.Forget("pinned", at)
				r.Forget("operator", at)
				at = at.Add(time.Hour)
				requireOK(t, r.Sweep(t.Context(), at))
				r.Forget("visible", at)
				requireOK(t, r.Sweep(t.Context(), at.Add(4*time.Minute)))
				if len(rec.processes) != 0 {
					t.Fatal("premature shutdown")
				}
				requireOK(t, r.Sweep(t.Context(), at.Add(5*time.Minute)))
				if !slices.Equal(rec.processes, []ProcessKey{key.poolKey()}) {
					t.Fatal(rec.processes)
				}
			}
		},
	)
	t.Run("Should preserve dormant windows unless an autonomous run ended", func(t *testing.T) {
		t.Parallel()
		rec := &idleRecorder{}
		rows := []BootTab{
			{"closed", "dead", true, true},
			{"keep", "live", true, true},
			{"orphan", "", true, false},
			{"human", "", false, false},
		}
		requireOK(t, ReapBootRows(t.Context(), rows, map[string]bool{"live": true}, rec.CloseIdleTab))
		if !slices.Equal(rec.tabs, []string{"closed", "orphan"}) {
			t.Fatal(rec.tabs)
		}
	})
}
