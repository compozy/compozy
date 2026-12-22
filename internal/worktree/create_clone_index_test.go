package worktree

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/config"
)

func TestCloneIndex(t *testing.T) {
	t.Parallel()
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
			entries[1].path != "link" || entries[2].path != "module" ||
			entries[0].gitlink || entries[1].gitlink || !entries[2].gitlink {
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
		for _, mutate := range []func([]byte) []byte{
			func(b []byte) []byte { binary.BigEndian.PutUint32(b[4:], 4); return b },
			func(b []byte) []byte { binary.BigEndian.PutUint16(b[72:], 0x4000); return b },
			func(b []byte) []byte { return b[:80] },
		} {
			broken := mutate(append([]byte(nil), raw...))
			sealIndex(broken)
			if _, err := parseIndexFiles(broken); !errors.Is(err, errIndexUnsupported) {
				t.Fatalf("unsupported index: %v", err)
			}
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
