package profiling

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestArchiveStore(t *testing.T) {
	t.Parallel()
	t.Run("Should prune the oldest archives by count and bytes and preserve unrelated files", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		store, err := OpenArchiveStore(home, 2, 10)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := store.Close(); err != nil {
				t.Error(err)
			}
		})
		other := filepath.Join(home, captureDir, "notes.zip")
		if err := os.WriteFile(other, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		for i, size := range []int{2, 2, 2, 9} {
			if err := store.Save(time.Unix(int64(i), 0), "cpu", make([]byte, size)); err != nil {
				t.Fatal(err)
			}
			items, err := ListCaptures(home)
			if err != nil {
				t.Fatal(err)
			}
			want := []int{1, 2, 2, 1}[i]
			if len(items) != want || !items[0].CreatedAt.Equal(time.Unix(int64(i+1-want), 0)) {
				t.Fatalf("archives = %+v", items)
			}
			info, err := os.Stat(filepath.Join(home, captureDir, items[0].Name))
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Fatalf("mode = %v", info.Mode())
			}
		}
		if err := store.Save(time.Unix(5, 0), "write", make([]byte, 11)); !errors.Is(err, errLimit) {
			t.Fatalf("oversize error = %v", err)
		}
		if _, err := os.Stat(other); err != nil {
			t.Fatal(err)
		}
		items, err := ListCaptures(home)
		if err != nil || len(items) != 1 || items[0].Bytes != 9 {
			t.Fatalf("previous capture lost: %v %v", items, err)
		}
	})
	t.Run("Should reject a capture directory outside the home", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		if err := os.Symlink(t.TempDir(), filepath.Join(home, captureDir)); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		store, err := OpenArchiveStore(home, 1, 100)
		if err == nil {
			t.Fatal("accepted symlink", store.Close())
		}
		if !strings.Contains(err.Error(), "invalid capture directory") {
			t.Fatalf("symlink error = %v", err)
		}
	})
}
