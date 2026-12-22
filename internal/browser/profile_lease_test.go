package browser

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"slices"
	"testing"
)

type testCipher struct{ cipher.AEAD }

func (c testCipher) Seal(plain, aad []byte) ([]byte, error) {
	return c.AEAD.Seal(nil, nil, plain, aad), nil
}
func (c testCipher) Open(sealed, aad []byte) ([]byte, error) {
	return c.AEAD.Open(nil, nil, sealed, aad)
}

type switchFixture struct {
	checkpoints         []CookieCheckpoint
	target              []Cookie
	failed              string
	committed, finished bool
}

func (f *switchFixture) SaveCheckpoint(_ context.Context, expected uint64, v CookieCheckpoint) error {
	if expected != 7 || v.Generation > expected && f.failed == "save" {
		return context.Canceled
	}
	f.checkpoints = append(f.checkpoints, v)
	return nil
}
func (f *switchFixture) Quiesce(context.Context, []string) error { return nil }
func (f *switchFixture) ExportCookies(context.Context) ([]Cookie, error) {
	return []Cookie{{Name: "session", Value: "x", Session: true}, {Name: "expired", Expires: 1}}, nil
}
func (f *switchFixture) Launch(context.Context, RuntimeKind, []string) error {
	if f.failed == "launch" {
		return context.Canceled
	}
	f.target = []Cookie{{Name: "deleted"}}
	return nil
}
func (f *switchFixture) ClearTargetCookies(context.Context) error { f.target = nil; return nil }
func (f *switchFixture) ImportCookies(_ context.Context, v []Cookie) (CookieImportReport, error) {
	if f.failed == "import" {
		return CookieImportReport{}, context.Canceled
	}
	f.target = append(f.target, v...)
	return CookieImportReport{ImportedCount: len(v)}, nil
}
func (f *switchFixture) Finish(_ context.Context, commit bool) error {
	f.finished = true
	f.committed = commit
	return nil
}

func TestProfileLease(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the new page lease after a late release", func(t *testing.T) {
		t.Parallel()
		var registry ProfileLeases
		l, err := registry.For(ProcessKey{"p", "default"}, 1)
		requireOK(t, err)
		first, next := pageKey{"tab", 1}, pageKey{"tab", 2}
		_, err = l.Acquire(first, RuntimeHeadless, false)
		requireOK(t, err)
		_, err = l.Acquire(next, RuntimeHeadless, false)
		requireOK(t, err)
		l.Release(first)
		l.Release(first)
		_, err = l.Acquire(pageKey{"other", 3}, RuntimeDesktop, true)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		l.Release(next)
		_, err = l.Acquire(pageKey{"other", 3}, RuntimeDesktop, true)
		requireOK(t, err)
	})
	t.Run("Should join the active lease and isolate CompozyOS profiles", func(t *testing.T) {
		t.Parallel()
		var registry ProfileLeases
		key := ProcessKey{"p", "default"}
		l, err := registry.For(key, 7)
		requireOK(t, err)
		_, err = l.Acquire(pageKey{"a", 1}, RuntimeDesktop, true)
		requireOK(t, err)
		same, err := registry.For(key, 7)
		requireOK(t, err)
		rt, err := same.Acquire(pageKey{"b", 1}, RuntimeAuto, false)
		requireOK(t, err)
		if rt != RuntimeDesktop {
			t.Fatal(rt)
		}
		_, err = l.Acquire(pageKey{"c", 1}, RuntimeHeadless, false)
		requireCode(t, err, ErrorCodeProfileRuntimeConflict)
		key.ProfileID = "other"
		other, err := registry.For(key, 1)
		requireOK(t, err)
		_, err = other.Acquire(pageKey{"c", 1}, RuntimeHeadless, false)
		requireOK(t, err)
	})
	t.Run("Should replace cookies and advance the generation only after durable success", func(t *testing.T) {
		t.Parallel()
		block, err := aes.NewCipher(make([]byte, 32))
		requireOK(t, err)
		aead, err := cipher.NewGCMWithRandomNonce(block)
		requireOK(t, err)
		for _, fail := range []string{"launch", "import", "save", ""} {
			var registry ProfileLeases
			key := ProcessKey{"p", "default"}
			l, err := registry.For(key, 7)
			requireOK(t, err)
			for _, tab := range []string{"a", "b"} {
				_, err = l.Acquire(pageKey{tab, 1}, RuntimeHeadless, false)
				requireOK(t, err)
			}
			op := &switchFixture{failed: fail}
			syncer := CookieSync{testCipher{aead}, op}
			req := SwitchRuntimeRequest{Runtime: RuntimeDesktop}
			_, err = l.SwitchRuntime(t.Context(), pageKey{"a", 1}, req, syncer, op)
			requireCode(t, err, ErrorCodeProfileRuntimeConflict)
			req.Scope = "profile"
			l.savedGeneration = 7
			result, err := l.SwitchRuntime(t.Context(), pageKey{"a", 1}, req, syncer, op)
			if l.savedGeneration != 0 {
				t.Fatal("switch retained a stale checkpoint digest")
			}
			runtime, gen, tabs := l.State()
			if !op.finished || !slices.Equal(tabs, []string{"a", "b"}) || len(op.checkpoints) == 0 {
				t.Fatal("missing cleanup or backup")
			}
			if fail != "" {
				if !errors.Is(err, context.Canceled) || gen != 7 || runtime != RuntimeHeadless || op.committed ||
					len(op.checkpoints) != 1 {
					t.Fatal(fail, gen, err)
				}
				continue
			}
			requireOK(t, err)
			if gen != 8 || !op.committed || runtime != RuntimeDesktop || len(result.Warnings) == 0 ||
				len(op.target) != 1 ||
				op.target[0].Name != "session" {
				t.Fatal(gen, result)
			}
			for i, cp := range op.checkpoints {
				saved, err := syncer.Open(key, 7+uint64(i), cp.Ciphertext)
				requireOK(t, err)
				if !slices.Equal(saved, op.target) {
					t.Fatal("cookie drift")
				}
				other := ProcessKey{ProfileID: "other", BrowserProfile: key.BrowserProfile}
				if _, err = syncer.Open(other, cp.Generation, cp.Ciphertext); err == nil {
					t.Fatal("accepted cookies from another CompozyOS profile")
				}
				if _, err = syncer.Open(key, 9, cp.Ciphertext); err == nil {
					t.Fatal("accepted stale generation")
				}
			}
		}
	})
}
