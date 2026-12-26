package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/attachments"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

func hasFirstPromptContent[T any](message string, files []T) bool {
	return strings.TrimSpace(message) != "" || len(files) > 0
}

// Filter the source layer before merging explicit overrides. A native fork would
// copy the source's unrestricted mode when the child needs a narrower runtime.
func sideSourceRuntime(meta *store.SessionMeta) (*DeriveRuntime, bool) {
	source := forkRuntimeFromMeta(meta)
	if source == nil {
		return nil, true
	}
	options := source.ACPOptions
	source.ACPOptions = RestrictInheritedACPOptions(source.Provider, sidePermissions(meta), options)
	return source, len(source.ACPOptions) == len(options)
}

// The boolean selects the source route and permits a native fork.
func deriveChildRuntime(
	spec deriveSpec, meta *store.SessionMeta, name string, agent compozyconfig.AgentDef, cfg *compozyconfig.Config,
) (*DeriveRuntime, bool, error) {
	if spec.kind == store.LineageKindFork {
		return forkRuntimeFromMeta(meta), true, nil
	}
	if spec.kind != store.LineageKindSide {
		return spec.runtime, false, nil
	}
	same := name == strings.TrimSpace(meta.AgentName)
	source, compatible := sideSourceRuntime(meta)
	canFork := same && compatible
	if spec.runtime == nil {
		if same {
			return source, canFork, nil
		}
		return nil, false, nil
	}
	base := source
	if !same || base == nil {
		defaults, err := cfg.ResolveSessionAgent(agent, "")
		if err != nil {
			return nil, false, fmt.Errorf("%w: %w", ErrInvalidRuntimeOverride, err)
		}
		// Session startup applies target ACP defaults under the inherited permission ceiling.
		base = &DeriveRuntime{
			Provider: defaults.Provider, Model: defaults.Model,
			ReasoningEffort: defaults.ReasoningEffort, Speed: defaults.SpeedValue(),
		}
	}
	r := *spec.runtime
	r.Provider = firstTrimmedNonEmpty(r.Provider, base.Provider)
	if r.Speed == "" {
		r.Speed = base.Speed
	}
	if r.Provider == base.Provider {
		r.Model = firstTrimmedNonEmpty(r.Model, base.Model)
		if r.Model == base.Model {
			r.ReasoningEffort = firstTrimmedNonEmpty(r.ReasoningEffort, base.ReasoningEffort)
		}
		options, err := MergeRuntimeACPOptions(base.ACPOptions, r.ACPOptions)
		if err != nil {
			return nil, false, err
		}
		r.ACPOptions = options
		if canFork && source != nil && runtimeSelectionsEqual(RuntimeSelection(r), RuntimeSelection(*source)) {
			return source, true, nil
		}
	}
	selection, err := resolveSideRuntimeSelection(cfg, agent, r)
	if err != nil {
		return nil, false, err
	}
	inherit := canFork && source != nil && runtimeSelectionsEqual(selection, RuntimeSelection(*source))
	return new(DeriveRuntime(selection)), inherit, nil
}

func resolveSideRuntimeSelection(
	cfg *compozyconfig.Config, agent compozyconfig.AgentDef, r DeriveRuntime,
) (RuntimeSelection, error) {
	resolved, err := cfg.ResolveSessionAgentWithRuntime(agent, compozyconfig.RuntimeOverrides{
		Provider: r.Provider, Model: r.Model, Reasoning: r.ReasoningEffort,
	})
	if err != nil {
		return RuntimeSelection{}, fmt.Errorf("%w: %w", ErrInvalidRuntimeOverride, err)
	}
	r.Provider, r.Model, r.ReasoningEffort = resolved.Provider, resolved.Model, resolved.ReasoningEffort
	if r.Speed == "" {
		r.Speed = resolved.SpeedValue()
	}
	return NormalizeRuntimeSelection(RuntimeSelection(r))
}

type sideAttachmentToken struct {
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Name   string `json:"name,omitempty"`
}

func normalizeSideAttachments(raw []SideAttachmentInput) ([]SideAttachmentInput, error) {
	inputs := slices.Clone(raw)
	for i := range inputs {
		a := &inputs[i]
		if a.SourceAttachmentID != "" {
			if a.Bytes != nil || a.LocalFilePath != "" {
				return nil, fmt.Errorf("%w: choose a source attachment or a local file", ErrValidation)
			}
			id, err := attachments.ParseAttachmentID(strings.TrimSpace(a.SourceAttachmentID))
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrValidation, err)
			}
			a.SourceAttachmentID = id
			a.ContentSHA256 = strings.TrimPrefix(id, "att_")
			continue
		}
		a.DisplayName = strings.TrimSpace(a.DisplayName)
		if a.Bytes == nil || a.DisplayName == "" {
			return nil, fmt.Errorf("%w: attachment content and name are required", ErrValidation)
		}
		a.Bytes = slices.Clone(a.Bytes)
		digest := sha256.Sum256(a.Bytes)
		a.ContentSHA256 = hex.EncodeToString(digest[:])
	}
	return inputs, nil
}

func (spec deriveSpec) attachmentTokens() []sideAttachmentToken {
	var tokens []sideAttachmentToken
	for _, a := range spec.attachments {
		token := sideAttachmentToken{Kind: "source_id", ID: a.SourceAttachmentID}
		if a.SourceAttachmentID == "" {
			token = sideAttachmentToken{Kind: "local", SHA256: a.ContentSHA256, Name: a.DisplayName}
		}
		tokens = append(tokens, token)
	}
	return tokens
}

func (spec deriveSpec) stagingPins(childID string) map[string][]string {
	pins := make(map[string][]string)
	for _, a := range spec.attachments {
		if a.SourceAttachmentID != "" {
			pins[spec.sourceID] = append(pins[spec.sourceID], a.SourceAttachmentID)
		}
		pins[childID] = append(pins[childID], "att_"+a.ContentSHA256)
	}
	return pins
}

func stageSideAttachments(
	ctx context.Context,
	fs attachments.StagingStore,
	spec deriveSpec,
	childID string,
) ([]store.SessionInputAttachment, error) {
	batch := make([]attachments.PutRequest, 0, len(spec.attachments))
	for _, a := range spec.attachments {
		req := attachments.PutRequest{
			WorkspaceID: spec.workspaceID,
			SessionID:   childID,
			Name:        a.DisplayName,
			Data:        a.Bytes,
		}
		if a.SourceAttachmentID != "" {
			file, ref, err := fs.Open(ctx, spec.workspaceID, spec.sourceID, a.SourceAttachmentID)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrValidation, err)
			}
			req.Name = ref.Name
			req.Data, err = io.ReadAll(io.LimitReader(file, ref.Bytes+1))
			if err := errors.Join(err, file.Close()); err != nil {
				return nil, err
			}
			digest := sha256.Sum256(req.Data)
			if hex.EncodeToString(digest[:]) != a.ContentSHA256 {
				return nil, attachments.ErrCorrupt
			}
		}
		batch = append(batch, req)
	}
	refs, err := fs.PutStagedBatch(ctx, batch)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	meta := make([]AttachmentMeta, 0, len(refs))
	for _, ref := range refs {
		meta = append(meta, AttachmentMetaFromRef(ref))
	}
	return storeAttachments(meta), nil
}

// sideFirstMessagePending reports whether the first message of a side has not reached its agent.
// The first dispatch consumes the imported context, whichever message it carries.
func sideFirstMessagePending(derivation *store.SessionDerivation, imported *store.SessionImportedContext) bool {
	return derivation != nil && derivation.Kind == store.LineageKindSide &&
		hasFirstPromptContent(derivation.FirstPrompt.Message, derivation.FirstPrompt.Attachments) &&
		imported != nil && imported.Consumed == nil
}

// UndeliveredFirstMessage returns the first message of a side that its agent did not get. The
// transcript has no row for it.
func (i *Info) UndeliveredFirstMessage() (store.SessionFirstPrompt, bool) {
	if i == nil || i.Derivation == nil || !i.FirstMessagePending {
		return store.SessionFirstPrompt{}, false
	}
	return i.Derivation.FirstPrompt, true
}

func (m *Manager) recoverSideFirstPrompt(
	ctx context.Context,
	derivations store.SessionDerivationStore,
	info *Info,
) error {
	if info == nil || info.Derivation == nil || info.Derivation.Kind != store.LineageKindSide ||
		info.ArchivedAt != nil {
		return nil
	}
	fp := info.Derivation.FirstPrompt
	// A requested stop can remove the side from memory before the failure is recorded, and it decided
	// against the message. A staged message was never admitted, so it stays due.
	stopped := info.State == StateStopped && info.StopActor != "" && info.StopActor != stopActorDaemon &&
		fp.State == store.SessionDerivationFirstPromptAdmitted
	if fp.Failed || stopped || !hasFirstPromptContent(fp.Message, fp.Attachments) {
		return nil
	}
	// Inventory rows omit the imported context, and only it tells whether the agent got the message.
	meta, err := m.readSessionMetaReadOnly(ctx, info.ID)
	if err != nil {
		return err
	}
	if !sideFirstMessagePending(meta.Derivation, meta.ImportedContext) {
		return nil
	}
	key := info.Derivation.IdempotencyKey
	receipt, found, err := derivations.SessionDerivationReceipt(ctx, info.WorkspaceID, key, info.ProfileID)
	if err != nil || !found || receipt.ChildSessionID != info.ID || receipt.ChildDeletedAt != nil {
		return err
	}
	spec := deriveSpec{
		kind:        store.LineageKindSide,
		workspaceID: info.WorkspaceID,
		profileID:   info.ProfileID,
		key:         key,
		fingerprint: receipt.RequestFingerprint,
	}
	_, _, err = m.replayDeriveReceipt(ctx, derivations, spec)
	return err
}
