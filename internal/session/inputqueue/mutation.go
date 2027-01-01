package inputqueue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
)

type mutationApply func(
	context.Context,
	string,
	string,
	store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error)

type mutationSpec struct {
	sessionID        string
	entryID          string
	text             string
	targetTurnID     string
	messageID        string
	idempotencyKey   string
	mode             string
	delivery         string
	skillInvocations []commandpkg.Invocation
	admission        MentionAdmission
	apply            mutationApply
}

// Replace atomically replaces one queued input with a new queue identity.
func (s *Service) Replace(
	ctx context.Context,
	sessionID string,
	entryID string,
	text string,
	messageID string,
	idempotencyKey string,
	skillInvocations []commandpkg.Invocation,
	admission MentionAdmission,
) (store.SessionInputQueueEntry, bool, error) {
	return s.mutate(ctx, mutationSpec{
		sessionID:        sessionID,
		entryID:          entryID,
		text:             text,
		messageID:        messageID,
		idempotencyKey:   idempotencyKey,
		skillInvocations: append([]commandpkg.Invocation(nil), skillInvocations...),
		admission:        admission.clone(),
		mode:             store.SessionInputQueueModeQueue,
		delivery:         store.SessionInputDeliveryAfterTurn,
		apply:            s.store.ReplaceSessionInput,
	})
}

// PromoteToSteer atomically replaces one queued input with priority steering input.
func (s *Service) PromoteToSteer(
	ctx context.Context,
	sessionID string,
	entryID string,
	text string,
	targetTurnID string,
	messageID string,
	idempotencyKey string,
	skillInvocations []commandpkg.Invocation,
	admission MentionAdmission,
) (store.SessionInputQueueEntry, bool, error) {
	return s.mutate(ctx, mutationSpec{
		sessionID:        sessionID,
		entryID:          entryID,
		text:             text,
		targetTurnID:     targetTurnID,
		messageID:        messageID,
		idempotencyKey:   idempotencyKey,
		skillInvocations: append([]commandpkg.Invocation(nil), skillInvocations...),
		admission:        admission.clone(),
		mode:             store.SessionInputQueueModeSteer,
		delivery:         store.SessionInputDeliveryInterruptThenPrompt,
		apply:            s.store.PromoteSessionInputToSteer,
	})
}

func (s *Service) mutate(
	ctx context.Context,
	spec mutationSpec,
) (store.SessionInputQueueEntry, bool, error) {
	targetSessionID := strings.TrimSpace(spec.sessionID)
	targetEntryID := strings.TrimSpace(spec.entryID)
	mutationID := durableMutationID(targetSessionID, targetEntryID, spec.idempotencyKey)
	if replayed, ok, err := s.replayMutation(
		ctx,
		targetSessionID,
		mutationID,
		spec.text,
		spec.messageID,
		spec.idempotencyKey,
		spec.mode,
		spec.delivery,
		spec.targetTurnID,
		spec.skillInvocations, spec.admission.SenderKey,
	); err != nil || ok {
		return replayed, false, err
	}
	existing, err := s.Get(ctx, targetSessionID, targetEntryID)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	origin := existing.Origin
	if len(spec.admission.Origin) > 0 {
		origin = spec.admission.Origin
	}
	attachments := append([]store.SessionInputAttachment(nil), existing.Attachments...)
	replacement, err := s.newInsert(insertSpec{
		sessionID:              targetSessionID,
		text:                   spec.text,
		origin:                 origin,
		mode:                   spec.mode,
		delivery:               spec.delivery,
		targetTurnID:           spec.targetTurnID,
		generation:             existing.SessionGeneration,
		runtime:                existing.Runtime,
		skillInvocations:       append([]commandpkg.Invocation(nil), spec.skillInvocations...),
		mentions:               cloneMentions(spec.admission.Mentions),
		humanIngress:           spec.admission.HumanIngress,
		appIngress:             spec.admission.AppIngress,
		attachments:            attachments,
		browserAnnotationsJSON: existing.BrowserAnnotationsJSON,
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	replacement.OriginSenderKey = spec.admission.SenderKey
	replacement.ID = mutationID
	replacement.MessageID = strings.TrimSpace(spec.messageID)
	replacement.IdempotencyKey = strings.TrimSpace(spec.idempotencyKey)
	return spec.apply(ctx, targetSessionID, targetEntryID, replacement)
}

// ReplayPromotion returns an exact prior queue-to-steer mutation without changing queue state.
func (s *Service) ReplayPromotion(
	ctx context.Context,
	sessionID string,
	entryID string,
	text string,
	targetTurnID string,
	messageID string,
	idempotencyKey string,
	skillInvocations []commandpkg.Invocation,
	senderKey string,
) (store.SessionInputQueueEntry, bool, error) {
	entry, found, err := s.replayMutation(
		ctx,
		strings.TrimSpace(sessionID),
		durableMutationID(sessionID, entryID, idempotencyKey),
		text,
		messageID,
		idempotencyKey,
		store.SessionInputQueueModeSteer,
		store.SessionInputDeliveryInterruptThenPrompt,
		targetTurnID,
		skillInvocations, senderKey,
	)
	if err != nil || !found {
		return entry, found, err
	}
	if entry.Status == store.SessionInputQueueStatusCanceled ||
		entry.Status == store.SessionInputQueueStatusFailed {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf(
			"%w: input %s is %s",
			store.ErrSessionPromptDispatchIndeterminate,
			entry.ID,
			entry.Status,
		)
	}
	return entry, true, nil
}

func (s *Service) replayMutation(
	ctx context.Context,
	sessionID string,
	mutationID string,
	text string,
	messageID string,
	idempotencyKey string,
	mode string,
	delivery string,
	targetTurnID string,
	skillInvocations []commandpkg.Invocation,
	senderKey string,
) (store.SessionInputQueueEntry, bool, error) {
	entry, err := s.store.GetSessionInputQueueEntry(ctx, sessionID, mutationID)
	if errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		return store.SessionInputQueueEntry{}, false, nil
	}
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	wrongSender := senderKey != "" && senderKey != entry.OriginSenderKey &&
		entry.OriginClass != store.SessionInputOriginClassHuman
	if wrongSender || !sameMutation(
		&entry, text, messageID, idempotencyKey, mode, delivery, targetTurnID, skillInvocations,
	) {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf(
			"%w: %s",
			store.ErrSessionInputMutationConflict,
			mutationID,
		)
	}
	return entry, true, nil
}

func durableMutationID(sessionID string, entryID string, idempotencyKey string) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{
		strings.TrimSpace(sessionID),
		strings.TrimSpace(entryID),
		strings.TrimSpace(idempotencyKey),
	}, "\x00")))
	return "inq_mut_" + hex.EncodeToString(digest[:16])
}

func sameMutation(
	entry *store.SessionInputQueueEntry,
	text string,
	messageID string,
	idempotencyKey string,
	mode string,
	delivery string,
	targetTurnID string,
	skillInvocations []commandpkg.Invocation,
) bool {
	// A promoted agent row keeps the sender's message id instead of the operator's. Mentions are not
	// compared: they derive from the compared text plus filesystem state, and the replayed row keeps the
	// mentions verified when the mutation was first applied.
	editable, promotable := entry.OriginMutationPermissions()
	preservedID := !editable && promotable && entry.OriginClass == store.SessionInputOriginClassHuman
	return entry.Text == store.NormalizeSessionInputText(text, entry.Origin) &&
		(entry.MessageID == strings.TrimSpace(messageID) || preservedID) &&
		entry.IdempotencyKey == strings.TrimSpace(idempotencyKey) &&
		entry.Mode == mode &&
		entry.MatchesRequestedDelivery(delivery) &&
		(strings.TrimSpace(targetTurnID) == "" || entry.TargetTurnID == strings.TrimSpace(targetTurnID)) &&
		slices.Equal(entry.SkillInvocations, skillInvocations)
}

func (s *Service) prepareAdmittedEntry(
	admission store.SessionPromptAdmissionRequest,
	spec insertSpec,
) (store.SessionPromptAdmissionStore, store.SessionInputQueueInsert, error) {
	admissionStore, ok := s.store.(store.SessionPromptAdmissionStore)
	if !ok {
		return nil, store.SessionInputQueueInsert{}, errors.New(
			"inputqueue: prompt admission store is required",
		)
	}
	spec.sessionID = admission.SessionID
	spec.origin = append(json.RawMessage(nil), admission.Origin...)
	spec.text = admission.AuthoredText
	spec.runtime = admission.Runtime.Value()
	spec.skillInvocations = append([]commandpkg.Invocation(nil), admission.SkillInvocations...)
	spec.mentionsJSON = admission.MentionsJSON
	spec.browserAnnotationsJSON = admission.BrowserAnnotationsJSON
	spec.humanIngress = admission.HumanIngress
	spec.appIngress = admission.AppIngress
	spec.attachments = append([]store.SessionInputAttachment(nil), admission.Attachments...)
	insert, err := s.newInsert(spec)
	if err != nil {
		return nil, store.SessionInputQueueInsert{}, err
	}
	if claim := admission.Interruption; claim != nil {
		insert.OwnerKind = store.SessionInputOwnerSynthetic
		insert.SyntheticPrompt = claim.Prompt.Clone()
		insert.TurnID = admission.TurnID
		insert.Priority = 1
	}
	insert.HumanSpawnOrigin = admission.HumanSpawnOrigin
	return admissionStore, insert, nil
}
