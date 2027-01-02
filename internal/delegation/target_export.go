package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	outputDir       = "output"
	collectedDir    = "collected"
	retentionPeriod = 14 * 24 * time.Hour
	maxFacts        = 64 << 20
	fileFailed      = "failed"
	fileLarge       = "too_large"
	fileEmpty       = "no_files"
	filePending     = "pending"
	fileReturned    = "returned"
	summaryLimit    = 20
)

type output struct {
	Code  worktree.SubagentReturn
	Tree  store.SubagentWorktreeState
	Pack  worktree.FilePack
	Files *hooks.SubagentFileReturnPayload
}

func (t *Target) capture(ctx context.Context, e *entry) *output {
	req := &e.admission.Request
	p := &e.progress
	out := &output{
		Tree: store.SubagentWorktreeState{
			ID:      e.row.WorktreeID,
			Name:    p.MessageID,
			Branch:  req.Branch,
			BaseRef: req.Head,
			BaseSHA: req.Head,
			Path:    p.Path,
		},
	}
	for range 3 {
		t.captureCode(ctx, e, out)
		if ctx.Err() != nil || out.Code.State != worktree.SubagentReturnFailed {
			break
		}
	}
	if wantsFiles(&req.Pack) {
		for range 3 {
			t.captureFiles(ctx, e, out)
			if ctx.Err() != nil || out.Files.State != fileFailed {
				break
			}
		}
	}
	return out
}

func (t *Target) captureCode(ctx context.Context, e *entry, out *output) {
	req, p := &e.admission.Request, &e.progress
	code, err := t.Trees.InspectSubagentReturn(ctx, p.Path, req.Head)
	if err != nil {
		code = worktree.SubagentReturn{Base: req.Head, State: worktree.SubagentReturnFailed}
	} else {
		out.Tree.Facts = store.SubagentWorktreeFacts{
			HeadSHA:      code.Head,
			CommitsAhead: &code.Commits,
			DirtyFiles:   &code.UncommittedFiles,
			ObservedAt:   t.Now().UTC(),
		}
		if code.Commits > 0 && t.Trees.PinSubagentCommit(ctx, p.Path, p.MessageID, code.Head) != nil {
			code.State = worktree.SubagentReturnFailed
		}
	}
	out.Code = code
}

func wantsFiles(p *worktree.FilePack) bool {
	return p.Requested || len(p.Files) > 0 || len(p.ReturnFiles) > 0
}

func (t *Target) captureFiles(ctx context.Context, e *entry, out *output) {
	dir := filepath.Join(t.directory(e), outputDir)
	f := &hooks.SubagentFileReturnPayload{State: fileFailed}
	out.Files = f
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	pack, skipped, err := t.Trees.CollectFiles(
		ctx,
		worktree.CollectInput{
			WorktreePath: e.progress.Path,
			Destination:  filepath.Join(dir, collectedDir),
			Input:        e.admission.Request.Pack,
		},
	)
	for _, entry := range skipped[:min(len(skipped), summaryLimit)] {
		f.Skipped = append(f.Skipped, hooks.SubagentSkippedFilePayload(entry))
	}
	if err != nil {
		if detail, ok := errors.AsType[*worktree.FileError](err); ok && detail.Code == filesTooLarge {
			f.State = fileLarge
			f.Path = e.progress.Path
		}
		return
	}
	f.State = fileEmpty
	if len(pack.Files) == 0 {
		return
	}
	pack.Path = ""
	out.Pack = pack
	f.State = filePending
	f.FilesTotal = len(pack.Files)
	for _, entry := range pack.Files {
		f.Bytes += entry.Size
		if len(f.Files) < summaryLimit {
			f.Files = append(f.Files, entry.Path)
		}
	}
}

func (t *Target) returnOp(ctx context.Context, e *entry, op string, c *Call) (Answer, error) {
	if e.row.ResultJSON == "" || (e.row.Phase != settled && e.row.Phase != closed) {
		return Answer{}, errInvalid
	}
	if e.row.Phase == closed {
		at, err := store.ParseTimestamp(e.row.UpdatedAt)
		if err != nil || !t.Now().Before(at.Add(retentionPeriod)) {
			return Answer{}, store.ErrDelegationNotFound
		}
	}
	dir := filepath.Join(t.directory(e), outputDir)
	if op == closeOp {
		return t.closeReturn(ctx, e, dir, c.Received)
	}
	if c.Export == factsPart {
		raw := e.row.ResultJSON
		return Answer{Part: &Part{Kind: factsPart, Size: int64(len(raw)), Digest: digest([]byte(raw))}, body: raw}, nil
	}
	var r Result
	if err := decode(e.row.ResultJSON, &r); err != nil || r.Output == nil {
		return Answer{}, errMissing
	}
	if c.Export != bundlePart && c.Export != filesPart {
		return Answer{}, errInvalid
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Answer{}, err
	}
	path := filepath.Join(dir, c.Export)
	if _, err := os.Stat(path + ".received"); err == nil {
		return Answer{}, errMissing
	} else if !errors.Is(err, os.ErrNotExist) {
		return Answer{}, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return t.makePart(ctx, e, r.Output, c.Export, path)
	} else if err != nil {
		return Answer{}, err
	}
	return t.existingPart(path, c.Export)
}

func (t *Target) makePart(ctx context.Context, e *entry, out *output, kind, path string) (Answer, error) {
	if kind == filesPart {
		if out.Files == nil || len(out.Pack.Files) == 0 {
			return Answer{}, errMissing
		}
		dir := filepath.Dir(path)
		out.Pack.Path = filepath.Join(dir, collectedDir)
		if err := worktree.AuthorizeReturnedPack(&e.admission.Request.Pack, &out.Pack); err != nil {
			return Answer{}, err
		}
		part, err := stagePack(ctx, dir, &out.Pack)
		return Answer{Part: &part, path: path}, err
	}
	if out.Code.Commits <= 0 || out.Code.Head == "" {
		return Answer{}, errMissing
	}
	ws, err := t.Trees.DelegationWorkspace(ctx, e.row.WorkspaceID, e.progress.ProfileID)
	if err != nil {
		return Answer{}, err
	}
	b, err := t.Trees.CaptureSubagentBundle(ctx, ws.Root, worktree.SubagentBundleOptions{
		OwnerID: e.progress.MessageID, Head: out.Code.Head, KnownCommits: []string{out.Code.Base},
		BundlePath: path, MaxBundleBytes: t.BundleLimit,
	})
	if large, ok := errors.AsType[*worktree.ErrCodeTooLarge](err); ok {
		return Answer{Part: &Part{Kind: kind, Size: large.Size}, Limit: large.Limit}, nil
	}
	if err != nil {
		return Answer{}, err
	}
	return Answer{Part: &Part{Kind: kind, Size: b.Size, Digest: b.SHA256}, path: path}, nil
}

func (t *Target) existingPart(path, kind string) (Answer, error) {
	file, err := os.Open(path)
	if err != nil {
		return Answer{}, err
	}
	hash := sha256.New()
	n, err := io.Copy(hash, file)
	if err := errors.Join(err, file.Close()); err != nil {
		return Answer{}, err
	}
	return Answer{
		Part:  &Part{Kind: kind, Size: n, Digest: hex.EncodeToString(hash.Sum(nil))},
		path:  path,
		Limit: t.BundleLimit,
	}, nil
}

func (t *Target) closeReturn(ctx context.Context, e *entry, dir string, receivedParts []string) (Answer, error) {
	for _, name := range receivedParts {
		if name != factsPart && name != bundlePart && name != filesPart {
			return Answer{}, errInvalid
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Answer{}, err
	}
	for _, name := range []string{bundlePart, filesPart} {
		if !slices.Contains(receivedParts, name) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path+".received", nil, 0600); err != nil {
			return Answer{}, err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Answer{}, err
		}
	}
	if slices.Contains(receivedParts, filesPart) {
		if err := os.RemoveAll(filepath.Join(dir, collectedDir)); err != nil {
			return Answer{}, err
		}
	}
	if slices.Contains(receivedParts, bundlePart) {
		if err := t.releaseReturnedPins(ctx, e); err != nil {
			return Answer{}, err
		}
	}
	if e.row.Phase != closed {
		if err := t.save(ctx, e, closed, true); err != nil {
			return Answer{}, err
		}
	}
	return Answer{State: &e.state}, nil
}

func (t *Target) releaseReturnedPins(ctx context.Context, e *entry) error {
	if !e.progress.Child || e.progress.Path == "" || e.progress.PinsReleased {
		return nil
	}
	if err := t.dropPins(ctx, e); err != nil || e.row.Phase != closed || !e.progress.PinsReleased {
		return err
	}
	// A late receipt must not restart the retention period.
	next := e.row
	raw, err := encode(&e.progress)
	if err != nil {
		return err
	}
	next.ProgressJSON = raw
	if err := t.DB.SaveTargetDelegation(ctx, &e.row, &next); err != nil {
		return err
	}
	e.row = next
	return nil
}
