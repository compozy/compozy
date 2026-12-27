package profiling

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"time"
)

const (
	captureDir  = "captures"
	captureTime = "20060102T150405.000000000Z"
)

var archivePattern = regexp.MustCompile(`^([0-9]{8}T[0-9]{6}\.[0-9]{9}Z)-(cpu|request|write)\.zip$`)

type SavedCapture struct {
	Name      string    `json:"name"`
	Trigger   string    `json:"trigger"`
	CreatedAt time.Time `json:"created_at"`
	Bytes     int64     `json:"bytes"`
}

// ListCaptures reads only archive metadata in the selected local home.
func ListCaptures(home string) (items []SavedCapture, err error) {
	root, err := openCaptures(home, false)
	if errors.Is(err, os.ErrNotExist) {
		return []SavedCapture{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return listArchives(root)
}

func openCaptures(home string, create bool) (root *os.Root, err error) {
	parent, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := parent.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
			if root != nil {
				err = errors.Join(err, root.Close())
				root = nil
			}
		}
	}()
	if create {
		if err := parent.Mkdir(captureDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := parent.Lstat(captureDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("profiling: invalid capture directory")
	}
	return parent.OpenRoot(captureDir)
}

func listArchives(root *os.Root) ([]SavedCapture, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	// Fixed-width UTC timestamps give lexical time order.
	items := []SavedCapture{}
	for _, entry := range entries {
		match := archivePattern.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() {
			continue
		}
		at, err := time.Parse(captureTime, match[1])
		if err != nil {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() {
			items = append(
				items,
				SavedCapture{Name: entry.Name(), Trigger: match[2], CreatedAt: at, Bytes: info.Size()},
			)
		}
	}
	return items, nil
}

// ArchiveStore has one writer, the daemon capture worker.
type ArchiveStore struct {
	root     *os.Root
	maxCount int
	maxBytes int64
}

func OpenArchiveStore(home string, count int, limit int64) (*ArchiveStore, error) {
	root, err := openCaptures(home, true)
	if err != nil {
		return nil, err
	}
	store := &ArchiveStore{root: root, maxCount: count, maxBytes: limit}
	if err := store.discardPartial(); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	if err := store.prune(0, 0); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return store, nil
}

func (s *ArchiveStore) Close() error { return s.root.Close() }

const pendingArchive = ".capture.zip.partial"

func (s *ArchiveStore) discardPartial() error {
	info, err := s.root.Lstat(pendingArchive)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("profiling: invalid pending capture")
	}
	return s.root.Remove(pendingArchive)
}

func (s *ArchiveStore) prune(count int, used int64) error {
	items, err := listArchives(s.root)
	if err != nil {
		return err
	}
	for i, item := range slices.Backward(items) {
		if count >= s.maxCount || item.Bytes > s.maxBytes-used {
			for _, old := range items[:i+1] {
				if err := s.root.Remove(old.Name); err != nil {
					return err
				}
			}
			break
		}
		used += item.Bytes
		count++
	}
	return nil
}

func (s *ArchiveStore) Save(at time.Time, trigger string, data []byte) (err error) {
	name := at.UTC().Format(captureTime) + "-" + trigger + ".zip"
	if !archivePattern.MatchString(name) {
		return ErrInvalid
	}
	if len(data) == 0 || int64(len(data)) > s.maxBytes {
		return errLimit
	}
	file, err := s.root.OpenFile(pendingArchive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.discardPartial())
		}
	}()
	if _, err = file.Write(data); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := s.prune(1, int64(len(data))); err != nil {
		return err
	}
	return s.root.Rename(pendingArchive, name)
}
