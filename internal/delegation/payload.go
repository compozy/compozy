package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

func (t *Target) directory(e *entry) string {
	return filepath.Join(t.Home, "delegations", e.row.SourceComputerID, e.row.DelegationID)
}

func (t *Target) payload(ctx context.Context, e *entry, p *Part, body io.Reader) (Answer, error) {
	if p == nil || p.Size < 0 || p.Digest == "" || e.row.PreparedJSON == "" {
		return Answer{}, errInvalid
	}
	if previous, ok := e.parts[p.Kind]; ok {
		if previous != *p {
			return Answer{}, errInvalid
		}
		return Answer{State: &e.state}, t.save(ctx, e, e.row.Phase, true)
	}
	if e.row.Phase != reserved && e.row.Phase != received {
		return Answer{}, errInvalid
	}
	if err := t.validatePayload(e, p); err != nil {
		return Answer{}, err
	}
	pack := e.admission.Request.Pack
	dir := t.directory(e)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Answer{}, err
	}
	path := filepath.Join(dir, p.Kind+".part")
	err := t.withRenewal(ctx, e, func() error {
		if err := receivePart(dir, path, p, body); err != nil {
			return err
		}
		if p.Kind == filesPart {
			pack.Path = filepath.Join(dir, filesPart)
			return unpack(ctx, path, &pack)
		}
		ws, err := t.Trees.DelegationWorkspace(ctx, e.row.WorkspaceID, e.progress.ProfileID)
		if err != nil {
			return err
		}
		return t.Trees.ImportSubagentStart(ctx, ws, e.progress.MessageID, e.admission.Request.Head,
			worktree.GitBundle{Path: path, Size: p.Size, SHA256: p.Digest}, t.BundleLimit)
	})
	if err != nil {
		return Answer{}, err
	}
	e.parts[p.Kind] = *p
	e.row.PartsJSON, err = encode(e.parts)
	if err != nil {
		return Answer{}, err
	}
	return Answer{State: &e.state}, t.save(ctx, e, received, true)
}

func (t *Target) validatePayload(e *entry, p *Part) error {
	switch p.Kind {
	case bundlePart:
		if !e.prepared.NeedsBundle || p.Size == 0 || t.BundleLimit > 0 && p.Size > t.BundleLimit {
			return errInvalid
		}
	case filesPart:
		pack := &e.admission.Request.Pack
		size, err := worktree.PackSize(pack)
		if err != nil || len(pack.Files) == 0 || size != p.Size {
			return errInvalid
		}
	default:
		return errInvalid
	}
	return nil
}

func unpack(ctx context.Context, path string, pack *worktree.FilePack) (err error) {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	return worktree.ReadPack(ctx, file, pack)
}

func receivePart(dir, path string, p *Part, body io.Reader) (err error) {
	file, err := os.CreateTemp(dir, ".incoming-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(file.Name()))
		}
	}()
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, p.Size+1))
	if err := errors.Join(copyErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if n != p.Size || hex.EncodeToString(hash.Sum(nil)) != p.Digest {
		return errInvalid
	}
	return os.Rename(file.Name(), path)
}

// A long fetch or transfer must not yield its reservation to another automatic start.
func (t *Target) withRenewal(ctx context.Context, e *entry, fn func() error) error {
	slot := e.progress.Slot
	if slot.ID == "" {
		return fn()
	}
	stop := make(chan struct{})
	done := make(chan session.SlotGrant, 1)
	go func() {
		tick := time.NewTicker(session.SlotGrantTTL / 3)
		defer tick.Stop()
		for {
			if renewed, err := t.Slots.RenewSlot(slot.Owner, slot.ID); err == nil {
				slot = renewed
			}
			select {
			case <-ctx.Done():
				done <- slot
				return
			case <-stop:
				done <- slot
				return
			case <-tick.C:
			}
		}
	}()
	err := fn()
	close(stop)
	e.progress.Slot = <-done
	return err
}
