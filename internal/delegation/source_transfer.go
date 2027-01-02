package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *Source) directory(e *sendEntry) string {
	return filepath.Join(s.Home, inputStageRoot, e.row.DelegationID)
}

func (s *Source) prepareParts(ctx context.Context, e *sendEntry) error {
	id := e.row.DelegationID
	t := &e.transfer
	if t.Prepared == nil {
		reply, err := s.Client.Send(ctx, e.row.ComputerID, prepare, &Call{ID: id}, "")
		if err != nil {
			return err
		}
		if reply.Refusal != "" {
			return &Refusal{Code: reply.Refusal, Name: reply.Name}
		}
		if reply.Prepared == nil {
			return errInvalid
		}
		t.Prepared = reply.Prepared
		next := e.row
		next.LastContactAt = timestamp(s.Now())
		if err := s.save(ctx, e, &next, func(r *store.SessionSubagent) error {
			var p store.ComputerPlacement
			if err := decode(r.PlacementJSON, &p); err != nil {
				return err
			}
			p.FetchFailed = t.Prepared.FetchError != ""
			var encodeErr error
			r.PlacementJSON, encodeErr = encode(&p)
			if encodeErr != nil {
				return encodeErr
			}
			return facts(func(f *RemoteFacts) { f.connectedAt(next.LastContactAt) })(r)
		}); err != nil {
			return err
		}
	}
	if !t.Prepared.NeedsBundle && len(e.req.Wire.Pack.Files) == 0 {
		return nil
	}
	dir := s.directory(e)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if t.Prepared.NeedsBundle && t.Bundle.Path == "" {
		path := filepath.Join(dir, "bundle-"+strconv.FormatInt(e.row.Attempt, 10))
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		bundle, err := s.Trees.CaptureSubagentBundle(ctx, e.req.ProjectRoot, worktree.SubagentBundleOptions{
			OwnerID:        id,
			Head:           e.req.Wire.Head,
			KnownCommits:   t.Prepared.KnownCommits,
			BundlePath:     path,
			MaxBundleBytes: s.BundleLimit,
		})
		if err != nil {
			return err
		}
		t.Bundle = bundle
	}
	if len(e.req.Wire.Pack.Files) > 0 && t.Files.Digest == "" {
		pack := e.req.Wire.Pack
		pack.Path = e.req.PackPath
		part, err := stagePack(ctx, dir, &pack)
		if err != nil {
			return err
		}
		t.Files = part
	}
	next := e.row
	return s.save(ctx, e, &next, nil)
}

func stagePack(ctx context.Context, dir string, pack *worktree.FilePack) (Part, error) {
	size, err := worktree.PackSize(pack)
	if err != nil {
		return Part{}, err
	}
	file, err := os.CreateTemp(dir, ".pack-*")
	if err != nil {
		return Part{}, err
	}
	hash := sha256.New()
	err = worktree.WritePack(ctx, io.MultiWriter(file, hash), pack)
	if err = errors.Join(err, file.Sync(), file.Close()); err == nil {
		err = os.Rename(file.Name(), filepath.Join(dir, filesPart))
	}
	if err != nil {
		return Part{}, errors.Join(err, os.Remove(file.Name()))
	}
	return Part{Kind: filesPart, Size: size, Digest: hex.EncodeToString(hash.Sum(nil))}, nil
}

func (s *Source) sendParts(ctx context.Context, e *sendEntry) error {
	if err := s.prepareParts(ctx, e); err != nil {
		return err
	}
	b := e.transfer.Bundle
	parts := []struct {
		part Part
		path string
	}{
		{Part{Kind: bundlePart, Size: b.Size, Digest: b.SHA256}, b.Path},
		{e.transfer.Files, filepath.Join(s.directory(e), filesPart)},
	}
	for _, p := range parts {
		if p.part.Digest == "" {
			continue
		}
		reply, err := s.Client.Send(
			ctx,
			e.row.ComputerID,
			payload,
			&Call{ID: e.row.DelegationID, Part: &p.part},
			p.path,
		)
		if err != nil {
			return err
		}
		if reply.Refusal != "" {
			return &Refusal{Code: reply.Refusal, Name: reply.Name}
		}
		if reply.State == nil || reply.State.ID != e.row.DelegationID {
			return errInvalid
		}
		e.contact = timestamp(s.Now())
	}
	return nil
}
