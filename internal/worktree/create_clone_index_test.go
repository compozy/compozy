package worktree

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/config"
)

func TestCloneIndex(t *testing.T) {
	t.Parallel()
	t.Run("Should stop canceled collision scans without changing stat fields", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		raw := makeCloneIndexFixture("A", "a")
		entries, err := parseIndexFiles(raw)
		if err != nil {
			t.Fatal(err)
		}
		recordIndexStat(raw, entries[0], indexStat{ctimeSec: 1, ctimeNsec: 2, mtimeSec: 3, mtimeNsec: 4,
			dev: 5, ino: 6, uid: 7, gid: 8, size: 9})
		before := append([]byte(nil), raw...)
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".GIT"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if count := clearCloneCollisions(ctx, root, entries, []bool{true, false}, raw); count != 0 {
			t.Fatalf("accepted count = %d, want 0", count)
		}
		if !bytes.Equal(raw, before) {
			t.Fatal("canceled scan changed index")
		}
		if clonePathsCollide(ctx, root, entries) {
			t.Fatal("canceled scan reported collision")
		}
	})

	t.Run("Should join canceled clone workers before returning", func(t *testing.T) {
		t.Parallel()
		const name = "joined"
		donor, target := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(donor, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		raw := makeCloneIndexFixture(name)
		entries, err := parseIndexFiles(raw)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release := make(chan struct{})
			service := &Service{cloneFile: func(string, string) error {
				cancel()
				<-release
				return ctx.Err()
			}}
			var returned atomic.Bool
			go func() {
				service.cloneEntries(ctx, donor, target, cloneModes{}, time.Now(), entries, nil, raw)
				returned.Store(true)
			}()
			synctest.Wait()
			if returned.Load() {
				t.Error("cloneEntries returned while a worker was active")
			}
			close(release)
			synctest.Wait()
			if !returned.Load() {
				t.Error("cloneEntries did not return after its worker finished")
			}
		})
	})

	t.Run("Should clear only accepted entries with an unaccepted hard link", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			t.Skip("file identity requires Unix")
		}
		root := t.TempDir()
		raw := makeCloneIndexFixture("accepted", "alias", "independent")
		entries, err := parseIndexFiles(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"accepted", "independent"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Link(filepath.Join(root, "accepted"), filepath.Join(root, "alias")); err != nil {
			t.Fatal(err)
		}
		stat := indexStat{ctimeSec: 1, ctimeNsec: 2, mtimeSec: 3, mtimeNsec: 4,
			dev: 5, ino: 6, uid: 7, gid: 8, size: 9}
		recordIndexStat(raw, entries[0], stat)
		recordIndexStat(raw, entries[2], stat)
		want := append([]byte(nil), raw...)
		recordIndexStat(want, entries[0], indexStat{})
		if count := clearCloneCollisions(t.Context(), root, entries, []bool{true, false, true}, raw); count != 1 {
			t.Fatalf("accepted count = %d, want 1", count)
		}
		if !bytes.Equal(raw, want) {
			t.Fatal("collision changed unexpected index fields")
		}
	})

	t.Run("Should record real index stat fields without changing Git content", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			t.Skip("index stat requires Unix")
		}
		f := newMoveFixture(t)
		for n := 1; n <= 9; n++ {
			f.write(f.source, strings.Repeat("x", n), "content\n")
		}
		executable := filepath.Join(f.source, "executable")
		f.write(f.source, "executable", "#!/bin/sh\n")
		if err := os.Chmod(executable, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("a.txt", filepath.Join(f.source, "link")); err != nil {
			t.Fatal(err)
		}
		f.git(f.source, "add", ".")
		f.git(f.source, "commit", "-m", "index fixture")
		f.git(f.source, "-c", "index.version=2", "read-tree", "HEAD")
		index := filepath.Join(f.source, ".git", "index")
		raw, err := os.ReadFile(index)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := parseIndexFiles(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !entry.regular {
				continue
			}
			file, err := os.Open(filepath.Join(f.source, entry.path))
			if err != nil {
				t.Fatal(err)
			}
			stat, statErr := readIndexStat(file)
			closeErr := file.Close()
			if err := errors.Join(statErr, closeErr); err != nil {
				t.Fatal(err)
			}
			recordIndexStat(raw, entry, stat)
		}
		sealIndex(raw)
		if err := os.WriteFile(index, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if changed := f.git(f.source, "diff-files", "--name-only"); changed != "link" {
			t.Fatalf("changed paths = %q, want link", changed)
		}
		f.git(f.source, "fsck")
	})
	t.Run("Should preserve an index lock owned by another writer", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		index := filepath.Join(t.TempDir(), "index")
		if err := os.WriteFile(index+".lock", []byte("other writer"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := f.service.writeCloneIndex(index, makeCloneIndexFixture("file")); !errors.Is(err, os.ErrExist) {
			t.Fatalf("lock error=%v", err)
		}
		raw, err := os.ReadFile(index + ".lock")
		if err != nil || string(raw) != "other writer" {
			t.Fatalf("foreign lock=%s error=%v", raw, err)
		}
	})

	t.Run("Should retain symlink and gitlink paths without cloning them", func(t *testing.T) {
		t.Parallel()
		raw := makeCloneIndexFixture("file", "link", "module")
		entries, err := parseIndexFiles(raw)
		if err != nil {
			t.Fatal(err)
		}
		binary.BigEndian.PutUint32(raw[entries[1].offset+24:], 0o120000)
		binary.BigEndian.PutUint32(raw[entries[2].offset+24:], 0o160000)
		sealIndex(raw)
		entries, err = parseIndexFiles(raw)
		if err != nil || len(entries) != 3 {
			t.Fatalf("entries=%v error=%v", entries, err)
		}
		if !entries[0].regular || entries[1].regular || entries[2].regular ||
			entries[1].path != "link" || entries[2].path != "module" {
			t.Fatalf("entries=%v", entries)
		}
	})

	t.Run("Should reject unsupported indexes and preserve long paths", func(t *testing.T) {
		t.Parallel()
		raw := makeCloneIndexFixture(strings.Repeat("a", 5000), "next")
		entries, err := parseIndexFiles(raw)
		if err != nil || len(entries) != 2 || len(entries[0].path) != 5000 || entries[1].path != "next" {
			t.Fatalf("entries=%v err=%v", entries, err)
		}
		for _, scenario := range []struct {
			name   string
			mutate func([]byte) []byte
		}{
			{"Should reject unsupported versions", func(b []byte) []byte {
				binary.BigEndian.PutUint32(b[4:], 4)
				return b
			}},
			{"Should reject extended flags", func(b []byte) []byte {
				binary.BigEndian.PutUint16(b[72:], 0x4000)
				return b
			}},
			{"Should reject truncated entries", func(b []byte) []byte { return b[:80] }},
		} {
			t.Run(scenario.name, func(t *testing.T) {
				t.Parallel()
				broken := scenario.mutate(append([]byte(nil), raw...))
				sealIndex(broken)
				if _, err := parseIndexFiles(broken); !errors.Is(err, errIndexUnsupported) {
					t.Fatalf("unsupported index: %v", err)
				}
			})
		}
	})
}

func makeCloneIndexFixture(paths ...string) []byte {
	raw := make([]byte, 12)
	copy(raw, "DIRC")
	binary.BigEndian.PutUint32(raw[4:], 2)
	binary.BigEndian.PutUint32(raw[8:], uint32(len(paths)))
	for _, path := range paths {
		entry := make([]byte, (62+len(path)+1+7)&^7)
		binary.BigEndian.PutUint32(entry[24:], 0o100644)
		binary.BigEndian.PutUint16(entry[60:], uint16(min(len(path), 4095)))
		copy(entry[62:], path)
		raw = append(raw, entry...)
	}
	raw = append(raw, make([]byte, 20)...)
	sealIndex(raw)
	return raw
}
