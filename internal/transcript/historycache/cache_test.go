package historycache

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/compozy/compozy/internal/transcript"
)

func TestSharedHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		page bool
	}{
		{"Should finish one load for two viewers when the first viewer cancels", false},
		{"Should keep a page transaction open for the remaining viewers", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var cache Cache
				var calls atomic.Int32
				release := make(chan struct{})
				load := func(ctx context.Context) (transcript.Entry, error) {
					calls.Add(1)
					<-release
					return transcript.Entry{Sequence: 7}, ctx.Err()
				}
				scope := Read{Cache: &cache, SessionID: "s"}
				readEntry := func(ctx context.Context) (transcript.Entry, error) {
					if tc.page {
						return scope.ReadEntry(ctx, 1, "entry", 7, transcript.DetailInline, load)
					}
					return cache.Entry(ctx, Key{SessionID: "s"}, load)
				}
				type result struct {
					entry transcript.Entry
					err   error
				}
				read := func(ctx context.Context) <-chan result {
					ch := make(chan result, 1)
					go func() {
						entry, err := readEntry(ctx)
						ch <- result{entry, err}
					}()
					return ch
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				first := read(ctx)
				synctest.Wait()
				second, third := read(t.Context()), read(t.Context())
				synctest.Wait()
				cancel()
				if tc.page {
					synctest.Wait()
					if len(first) != 0 {
						t.Fatal("transaction owner returned before the shared decode finished")
					}
					close(release)
				}
				if got := <-first; !errors.Is(got.err, context.Canceled) {
					t.Errorf("first read = %+v", got)
				}
				if !tc.page {
					close(release)
				}
				for _, ch := range []<-chan result{second, third} {
					if got := <-ch; got.err != nil || got.entry.Sequence != 7 {
						t.Errorf("shared read = %+v", got)
					}
				}
				if calls.Load() != 1 {
					t.Fatalf("loads = %d", calls.Load())
				}
			})
		})
	}
	t.Run("Should evict the least recently used entry and bypass an oversized value", func(t *testing.T) {
		t.Parallel()
		var cache Cache
		text := strings.Repeat("a", 1<<20)
		load := func(context.Context) (transcript.Entry, error) {
			return transcript.Entry{Message: transcript.UIMessage{Parts: []transcript.UIMessagePart{{Text: text}}}}, nil
		}
		read := func(seq int64) {
			t.Helper()
			entry, err := cache.Entry(t.Context(), Key{UpdatedSequence: seq}, load)
			if err != nil || entry.Message.Parts[0].Text != text {
				t.Fatalf("read %d: %v", seq, err)
			}
			if cache.Bytes() > 64<<20 {
				t.Fatalf("budget exceeded: %d", cache.Bytes())
			}
		}
		for seq := int64(1); seq <= 63; seq++ {
			read(seq)
		}
		read(1)
		read(64)
		if cache.entries[Key{UpdatedSequence: 2}] != nil || cache.entries[Key{UpdatedSequence: 1}] == nil ||
			len(cache.entries) != 63 {
			t.Fatal("expected only entry 2 to leave the cache")
		}
		before := cache.Bytes()
		text = strings.Repeat("x", (64<<20)+1)
		read(65)
		if cache.Bytes() != before || cache.entries[Key{UpdatedSequence: 65}] != nil {
			t.Fatal("oversized entry displaced history")
		}
	})
	t.Run("Should isolate every revision and forget only the selected session", func(t *testing.T) {
		t.Parallel()
		var cache Cache
		var calls atomic.Int64
		load := func(context.Context) (transcript.Entry, error) { return transcript.Entry{Sequence: calls.Add(1)}, nil }
		keys := []Key{
			{SessionID: "a"},
			{SessionID: "a", Epoch: 1},
			{SessionID: "a", Generation: 1},
			{SessionID: "a", EntryID: "other"},
			{SessionID: "a", UpdatedSequence: 1},
			{SessionID: "a", Details: transcript.DetailReference},
			{SessionID: "b"},
		}
		read := func(key Key, want int64) {
			t.Helper()
			entry, err := cache.Entry(t.Context(), key, load)
			if err != nil || entry.Sequence != want {
				t.Fatalf("key %+v = %d, %v, want %d", key, entry.Sequence, err, want)
			}
		}
		for i, key := range keys {
			read(key, int64(i+1))
			read(key, int64(i+1))
		}
		rev := cache.Revision()
		cache.Forget("a")
		if cache.Revision() == rev || len(cache.entries) != 1 {
			t.Fatal("incorrect invalidation")
		}
		read(Key{SessionID: "b"}, 7)
		read(Key{SessionID: "a"}, 8)
		stale := Read{Cache: &cache, SessionID: "a", Revision: rev}
		if _, err := stale.ReadEntry(t.Context(), 0, "", 0, 0, load); !errors.Is(err, errInvalidated) {
			t.Fatalf("old page: %v", err)
		}
	})
	t.Run("Should reject an invalidated flight and keep its replacement", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var cache Cache
			key := Key{SessionID: "a"}
			release := make(chan struct{})
			result := make(chan error, 1)
			go func() {
				_, err := cache.Entry(t.Context(), key, func(context.Context) (transcript.Entry, error) {
					<-release
					return transcript.Entry{Sequence: 1}, nil
				})
				result <- err
			}()
			synctest.Wait()
			cache.Forget("a")
			next, err := cache.Entry(t.Context(), key, func(context.Context) (transcript.Entry, error) {
				return transcript.Entry{Sequence: 2}, nil
			})
			close(release)
			synctest.Wait()
			if err != nil || next.Sequence != 2 || !errors.Is(<-result, errInvalidated) {
				t.Fatal("a reader received obsolete history")
			}
			got, err := cache.Entry(t.Context(), key, func(context.Context) (transcript.Entry, error) {
				return transcript.Entry{}, errors.New("unexpected load")
			})
			if err != nil || got.Sequence != 2 {
				t.Fatalf("replacement = %+v, %v", got, err)
			}
		})
	})
	t.Run("Should retry failed reads and isolate mutable stored content", func(t *testing.T) {
		t.Parallel()
		var cache Cache
		key := Key{SessionID: "a"}
		failure := errors.New("read failed")
		if _, err := cache.Entry(
			t.Context(),
			key,
			func(context.Context) (transcript.Entry, error) { return transcript.Entry{}, failure },
		); !errors.Is(err, failure) ||
			cache.Bytes() != 0 {
			t.Fatalf("load error = %v", err)
		}
		fixture := func() transcript.Entry {
			return transcript.Entry{
				Marker: &transcript.Marker{
					Summary:    "  stored  ",
					Evidence:   map[string]any{"nested": []any{"stored"}},
					Diagnostic: []byte("true"),
				},
				Message: transcript.UIMessage{Metadata: []byte("true"), Parts: []transcript.UIMessagePart{
					{
						Output:           []byte("true"),
						ToolPresentation: &transcript.ToolPresentationPart{Label: "label"},
						Details: &transcript.ToolCardDetails{
							Files:          []transcript.ToolCardFile{{Path: "a"}},
							Page:           &transcript.ToolCardPage{Title: "title"},
							Images:         []transcript.ToolImageRef{{Digest: "digest"}},
							InputShortened: []string{"field"},
							ExitCode:       new(3),
						},
					},
				}},
			}
		}
		load := func(context.Context) (transcript.Entry, error) { return fixture(), nil }
		got, err := cache.Entry(t.Context(), key, load)
		if err != nil {
			t.Fatal(err)
		}
		got.Marker.Evidence["nested"].([]any)[0] = "changed"
		got.Marker.Diagnostic[0] = 'x'
		got.Message.Metadata[0] = 'x'
		p := &got.Message.Parts[0]
		p.Output[0] = 'x'
		p.ToolPresentation.Label = ""
		p.Details.Files[0].Path = ""
		p.Details.Page.Title = ""
		p.Details.Images[0].Digest = ""
		p.Details.InputShortened[0] = ""
		*p.Details.ExitCode = 0
		again, err := cache.Entry(t.Context(), key, load)
		if err != nil || !reflect.DeepEqual(again, fixture()) || reflect.DeepEqual(got, again) {
			t.Fatalf("second read = %+v, %v", again, err)
		}
	})
}
