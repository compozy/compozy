package delegation

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const returnStageRoot = "delegation-returns"

type receipt struct {
	State
	Result    *Result
	Code      *hooks.SubagentCodeReturnPayload
	Files     *hooks.SubagentFileReturnPayload
	Parts     map[string]Part
	SettledAt *time.Time
	Retry     bool
	Lost      string
}

func (s *Source) receive(ctx context.Context, e *sendEntry) error {
	var r receipt
	if err := decode(e.row.ReturnJSON, &r); err != nil {
		return err
	}
	if r.SettledAt != nil && !r.Retry {
		return s.confirm(ctx, e, &r)
	}
	if !validID.MatchString(e.row.DelegationID) || !validID.MatchString(e.row.SubagentID) {
		return errInvalid
	}
	dir := filepath.Join(s.Home, returnStageRoot, e.row.DelegationID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.WarnContext(
				ctx,
				"Cannot remove temporary delegation files",
				"delegation_id",
				e.row.DelegationID,
				"error",
				err,
			)
		}
	}()
	if r.Result == nil {
		if err := s.fetchFacts(ctx, e, &r, dir); err != nil {
			if persist := s.recordContact(ctx, e, err); persist != nil {
				return persist
			}
			return err
		}
		if err := s.writeReceipt(ctx, e, &r, r.updateReturns); err != nil {
			return err
		}
	}
	if err := s.receiveParts(ctx, e, &r, dir); err != nil {
		return s.returnFailure(ctx, e, &r, err)
	}
	if err := s.settleReturn(ctx, e, &r); err != nil {
		return err
	}
	return s.confirm(ctx, e, &r)
}

func (s *Source) receiveParts(ctx context.Context, e *sendEntry, r *receipt, dir string) error {
	if r.Code.State == filePending {
		if err := s.receiveCode(ctx, e, r, dir); err != nil {
			return err
		}
	}
	if r.Files != nil && r.Files.State == filePending {
		if err := s.importFiles(ctx, e, r, dir); err != nil {
			if returnUnavailable(err) {
				return err
			}
			r.Files.State = fileFailed
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.writeReceipt(ctx, e, r, r.updateReturns); err != nil {
			return err
		}
	}
	return nil
}

func (s *Source) receiveCode(ctx context.Context, e *sendEntry, r *receipt, dir string) error {
	err := s.importCode(ctx, e, r, dir)
	if returnUnavailable(err) {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		r.Code.State = fileFailed
		if _, large := errors.AsType[*worktree.ErrCodeTooLarge](err); large {
			r.Code.State = fileLarge
		}
	}
	return s.writeReceipt(ctx, e, r, r.updateReturns)
}

func (s *Source) fetchPart(ctx context.Context, e *sendEntry, kind, path string) (Part, error) {
	answer, err := s.Client.Send(ctx, e.row.ComputerID, exportOp, &Call{ID: e.row.DelegationID, Export: kind}, path)
	if err != nil {
		return Part{}, err
	}
	e.contact = timestamp(s.Now())
	if answer.Refusal != "" || answer.Part == nil || answer.Part.Kind != kind {
		return Part{}, errInvalid
	}
	return *answer.Part, nil
}

func (s *Source) fetchFacts(ctx context.Context, e *sendEntry, r *receipt, dir string) error {
	path := filepath.Join(dir, factsPart)
	part, err := s.fetchPart(ctx, e, factsPart, path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var result Result
	if err := decode(string(data), &result); err != nil {
		return err
	}
	if !store.IsSubagentStatusTerminal(result.Status) || result.Status != r.Status {
		return errInvalid
	}
	r.Parts = map[string]Part{factsPart: part}
	r.Result = &result
	r.Code = &hooks.SubagentCodeReturnPayload{
		State:   string(worktree.SubagentReturnNoCommits),
		Merge:   unknown,
		BaseSHA: e.req.Wire.Head,
	}
	if wantsFiles(&e.req.Wire.Pack) {
		r.Files = &hooks.SubagentFileReturnPayload{State: fileEmpty}
	}
	out := result.Output
	if out == nil {
		return nil
	}
	if out.Code.Base != e.req.Wire.Head {
		return errInvalid
	}
	c := &out.Code
	r.Code.HeadSHA = c.Head
	r.Code.State = string(c.State)
	r.Code.Commits = c.Commits
	r.Code.UncommittedFiles = c.UncommittedFiles
	r.Code.ChangedFilesTotal = len(c.ChangedFiles)
	r.Code.ChangedFiles = c.ChangedFiles[:min(summaryLimit, len(c.ChangedFiles))]
	if r.Files != nil && out.Files != nil {
		f := *out.Files
		r.Files = &f
	}
	return nil
}

func (s *Source) publishPart(ctx context.Context, e *sendEntry, fn func() error) error {
	publish := func() error {
		current, err := s.DB.AttachedDelegation(ctx, e.row.SubagentID)
		if err != nil {
			return err
		}
		if current.DelegationID != e.row.DelegationID || current.Phase != returning ||
			current.UpdatedAt != e.row.UpdatedAt {
			return store.ErrDelegationConflict
		}
		return fn()
	}
	if s.Roster == nil {
		return publish()
	}
	return s.Roster.PublishRemotePart(ctx, e.grant.SessionID, publish)
}

func (s *Source) importCode(ctx context.Context, e *sendEntry, r *receipt, dir string) error {
	path := filepath.Join(dir, bundlePart)
	part, err := s.fetchPart(ctx, e, bundlePart, path)
	if err != nil {
		return err
	}
	b := worktree.GitBundle{Path: path, SHA256: part.Digest, Size: part.Size}
	err = s.publishPart(ctx, e, func() error {
		if err := session.TrackRemoteRef(
			s.Home,
			e.row.SubagentID,
			e.grant.WorkspaceID,
			e.grant.ProfileID,
			r.Code.HeadSHA,
		); err != nil {
			return err
		}
		ref, err := s.Trees.ImportSubagentReturn(
			ctx,
			e.req.ProjectRoot,
			e.row.SubagentID,
			r.Code.HeadSHA,
			b,
			s.BundleLimit,
		)
		if err != nil {
			return err
		}
		r.Code.Ref = ref
		r.Code.State = fileReturned
		r.Parts[bundlePart] = part
		return nil
	})
	if err == nil {
		r.Code.Merge = string(s.Trees.CheckSubagentMerge(ctx, e.req.Checkout, r.Code.HeadSHA))
	}
	return err
}

func (s *Source) importFiles(ctx context.Context, e *sendEntry, r *receipt, dir string) error {
	if r.Result.Output == nil {
		return errMissing
	}
	path := filepath.Join(dir, filesPart)
	part, err := s.fetchPart(ctx, e, filesPart, path)
	if err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer closePeerStream(ctx, file)
	pack := r.Result.Output.Pack
	pack.Path = filepath.Join(s.Home, "subagents", e.row.SubagentID, filesPart)
	return s.publishPart(ctx, e, func() error {
		if err := s.Trees.ReadReturnedPack(ctx, file, e.req.ProjectRoot, &e.req.Wire.Pack, &pack); err != nil {
			return err
		}
		r.Files.Path = pack.Path
		r.Files.State = fileReturned
		r.Parts[filesPart] = part
		return nil
	})
}

func (s *Source) writeReceipt(
	ctx context.Context,
	e *sendEntry,
	r *receipt,
	apply func(*store.SessionSubagent) error,
) error {
	next := e.row
	raw, err := encode(r)
	if err != nil {
		return err
	}
	next.ReturnJSON = raw
	next.Phase = returning
	if r.Lost != "" {
		next.Phase = closed
	} else if e.contact != "" {
		next.LastContactAt = e.contact
		update := apply
		apply = func(row *store.SessionSubagent) error {
			if update != nil {
				if err := update(row); err != nil {
					return err
				}
			}
			return facts(func(f *RemoteFacts) {
				f.Connection = connected
				f.LastContact = next.LastContactAt
			})(row)
		}
	}
	return s.save(ctx, e, &next, apply)
}

func (s *Source) confirm(ctx context.Context, e *sendEntry, r *receipt) error {
	receivedParts := []string{factsPart}
	if r.Code.State == fileReturned || r.Code.State == string(worktree.SubagentReturnNoCommits) {
		receivedParts = append(receivedParts, bundlePart)
	}
	if r.Files == nil || r.Files.State != fileFailed {
		receivedParts = append(receivedParts, filesPart)
	}
	if err := s.sendClose(ctx, e, receivedParts); err != nil {
		return err
	}
	if e.pending() {
		return computers.ErrRequestFailed
	}
	next := e.row
	next.Phase = closed
	return s.save(ctx, e, &next, nil)
}

func (s *Source) sendClose(ctx context.Context, e *sendEntry, parts []string) error {
	reply, err := s.Client.Send(ctx, e.row.ComputerID, closeOp, &Call{ID: e.row.DelegationID, Received: parts}, "")
	if errors.Is(err, computers.ErrNotFound) || errors.Is(err, store.ErrDelegationNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if reply.State == nil || reply.State.ID != e.row.DelegationID || reply.State.Phase != closed {
		return computers.ErrRequestFailed
	}
	return nil
}

func (s *Source) RetryReturn(ctx context.Context, id string) error {
	j, err := s.DB.AttachedDelegation(ctx, id)
	if errors.Is(err, store.ErrDelegationNotFound) {
		return session.ErrReturnNotNeeded
	}
	if err != nil {
		return err
	}
	release, err := s.locks.acquire(ctx, j.DelegationID)
	if err != nil {
		return err
	}
	defer release()
	current, err := s.DB.SourceDelegation(ctx, j.DelegationID)
	if err != nil {
		return err
	}
	var r receipt
	if err := decode(current.ReturnJSON, &r); err != nil {
		return err
	}
	if current.Attached == 0 || r.SettledAt == nil || r.Retry || r.Code == nil {
		return session.ErrReturnNotNeeded
	}
	code := r.Code.ExpiresAt != nil && (r.Code.State == fileFailed || r.Code.State == fileLarge)
	files := r.Files != nil && r.Files.ExpiresAt != nil && r.Files.State == fileFailed
	if !code && !files {
		return session.ErrReturnNotNeeded
	}
	if !s.Now().Before(r.SettledAt.Add(retentionPeriod)) {
		return session.ErrReturnExpired
	}
	if code {
		r.Code.State = filePending
		r.Code.ExpiresAt = nil
	}
	if files {
		r.Files.State = filePending
		r.Files.ExpiresAt = nil
	}
	r.Retry = true
	e, err := loadSend(current)
	if err != nil {
		return err
	}
	s.retry.clear("dispatch/" + j.DelegationID)
	return s.writeReceipt(ctx, e, &r, r.updateReturns)
}
