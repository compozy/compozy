package inputqueue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
)

const testQueueAttachmentID = "att_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestServiceNewInsertAttachments(t *testing.T) {
	t.Parallel()

	t.Run("Should prepare a validated queue insert without persisting it", func(t *testing.T) {
		t.Parallel()

		queueStore := &recordingQueueStore{}
		service, err := New(queueStore, Config{QueueCap: 10, MaxTextBytes: 64 << 10})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		insert, err := service.PrepareQueue(InputRequest{
			SessionID:  "sess-prepare",
			Text:       "prepared response",
			Generation: 3,
		})
		if err != nil {
			t.Fatalf("PrepareQueue() error = %v", err)
		}
		if insert.ID == "" || insert.SessionID != "sess-prepare" ||
			insert.Mode != store.SessionInputQueueModeQueue || insert.SessionGeneration != 3 {
			t.Fatalf("PrepareQueue() = %#v", insert)
		}
		if queueStore.enqueueCalls != 0 {
			t.Fatalf("EnqueueSessionInput() calls = %d, want 0", queueStore.enqueueCalls)
		}
	})

	t.Run("Should accept empty text when at least one attachment is present", func(t *testing.T) {
		t.Parallel()

		service := newTestQueueService(t)
		insert, err := service.newInsert(insertSpec{
			sessionID:   "sess-queue-attachments",
			mode:        store.SessionInputQueueModeQueue,
			delivery:    store.SessionInputDeliveryAfterTurn,
			attachments: []store.SessionInputAttachment{testQueueAttachment()},
		})
		if err != nil {
			t.Fatalf("newInsert() error = %v", err)
		}
		if insert.Text != "" {
			t.Fatalf("Text = %q, want empty", insert.Text)
		}
		if len(insert.Attachments) != 1 || insert.Attachments[0].ID != testQueueAttachmentID {
			t.Fatalf("Attachments = %#v, want the image-only snapshot", insert.Attachments)
		}
	})

	t.Run("Should reject empty text when attachments are absent", func(t *testing.T) {
		t.Parallel()

		service := newTestQueueService(t)
		_, err := service.newInsert(insertSpec{
			sessionID: "sess-queue-empty",
			mode:      store.SessionInputQueueModeQueue,
			delivery:  store.SessionInputDeliveryAfterTurn,
		})
		if !errors.Is(err, ErrInputTextRequired) {
			t.Fatalf("newInsert() error = %v, want %v", err, ErrInputTextRequired)
		}
	})

	t.Run("Should accept steer inserts that carry attachments", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			text string
		}{
			{name: "Should accept attachment-only steer input", text: ""},
			{name: "Should accept text and attachment steer input", text: "steer with text"},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				service := newTestQueueService(t)
				_, err := service.newInsert(insertSpec{
					sessionID:    "sess-queue-steer",
					mode:         store.SessionInputQueueModeSteer,
					delivery:     store.SessionInputDeliveryInterruptThenPrompt,
					targetTurnID: "turn-active",
					text:         test.text,
					attachments:  []store.SessionInputAttachment{testQueueAttachment()},
				})
				if err != nil {
					t.Fatalf("newInsert(%q) error = %v", test.text, err)
				}
			})
		}
	})
}

func TestServiceMutateAttachments(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve source attachments when a replace does not assert them", func(t *testing.T) {
		t.Parallel()

		source := store.SessionInputQueueEntry{
			ID:          "inq-source",
			SessionID:   "sess-mutate",
			Text:        "queued",
			Mode:        store.SessionInputQueueModeQueue,
			Delivery:    store.SessionInputDeliveryAfterTurn,
			Status:      store.SessionInputQueueStatusQueued,
			Attachments: []store.SessionInputAttachment{testQueueAttachment()},
		}
		queueStore := newMutationQueueStore(source)
		service := newTestMutationService(t, queueStore)
		entry, _, err := service.Replace(
			t.Context(),
			"sess-mutate",
			"inq-source",
			"edited text",
			"msg-replace",
			"idem-replace",
			nil,
			MentionAdmission{},
		)
		if err != nil {
			t.Fatalf("Replace() error = %v", err)
		}
		if queueStore.replaced == nil {
			t.Fatal("ReplaceSessionInput was not called")
		}
		if len(queueStore.replaced.Attachments) != 1 ||
			queueStore.replaced.Attachments[0].ID != testQueueAttachmentID {
			t.Fatalf("replacement attachments = %#v, want the source snapshot", queueStore.replaced.Attachments)
		}
		if len(entry.Attachments) != 1 {
			t.Fatalf("entry attachments = %#v, want the preserved snapshot", entry.Attachments)
		}
	})

	t.Run("Should preserve attachments when promoting attachment-only input to steer", func(t *testing.T) {
		t.Parallel()

		source := store.SessionInputQueueEntry{
			ID:          "inq-source",
			SessionID:   "sess-mutate",
			Text:        "",
			Mode:        store.SessionInputQueueModeQueue,
			Delivery:    store.SessionInputDeliveryAfterTurn,
			Status:      store.SessionInputQueueStatusQueued,
			Attachments: []store.SessionInputAttachment{testQueueAttachment()},
		}
		queueStore := newMutationQueueStore(source)
		service := newTestMutationService(t, queueStore)
		_, _, err := service.PromoteToSteer(
			t.Context(),
			"sess-mutate",
			"inq-source",
			"",
			"turn-1",
			"msg-promote",
			"idem-promote",
			nil,
			MentionAdmission{},
		)
		if err != nil {
			t.Fatalf("PromoteToSteer() error = %v", err)
		}
		if !queueStore.promoted || queueStore.replaced == nil || len(queueStore.replaced.Attachments) != 1 ||
			queueStore.replaced.Attachments[0] != source.Attachments[0] {
			t.Fatal("PromoteSessionInputToSteer did not preserve attachments")
		}
	})
}

type mutationQueueStore struct {
	recordingQueueStore
	entries  map[string]store.SessionInputQueueEntry
	replaced *store.SessionInputQueueInsert
	promoted bool
}

func newMutationQueueStore(entries ...store.SessionInputQueueEntry) *mutationQueueStore {
	indexed := make(map[string]store.SessionInputQueueEntry, len(entries))
	for index := range entries {
		indexed[entries[index].ID] = entries[index]
	}
	return &mutationQueueStore{entries: indexed}
}

func (s *mutationQueueStore) GetSessionInputQueueEntry(
	_ context.Context,
	_ string,
	entryID string,
) (store.SessionInputQueueEntry, error) {
	entry, ok := s.entries[entryID]
	if !ok {
		return store.SessionInputQueueEntry{}, store.ErrSessionInputQueueEntryNotFound
	}
	return entry, nil
}

func (s *mutationQueueStore) ReplaceSessionInput(
	_ context.Context,
	_ string,
	_ string,
	replacement store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	s.replaced = &replacement
	return store.SessionInputQueueEntry{
		ID:          replacement.ID,
		SessionID:   replacement.SessionID,
		Text:        replacement.Text,
		Attachments: replacement.Attachments,
	}, true, nil
}

func (s *mutationQueueStore) PromoteSessionInputToSteer(
	_ context.Context,
	_ string,
	_ string,
	replacement store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	s.promoted = true
	s.replaced = &replacement
	return store.SessionInputQueueEntry{ID: replacement.ID}, true, nil
}

var _ store.SessionInputQueueStore = (*mutationQueueStore)(nil)

func newTestMutationService(t *testing.T, queueStore store.SessionInputQueueStore) *Service {
	t.Helper()

	service, err := New(queueStore, Config{QueueCap: 10, MaxTextBytes: 64 << 10})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return service
}

func newTestQueueService(t *testing.T) *Service {
	t.Helper()

	service, err := New(&recordingQueueStore{}, Config{QueueCap: 10, MaxTextBytes: 64 << 10})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return service
}

func testQueueAttachment() store.SessionInputAttachment {
	return store.SessionInputAttachment{
		ID:       testQueueAttachmentID,
		Name:     "shot.png",
		MIMEType: "image/png",
		Bytes:    1024,
		SHA256:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Kind:     store.SessionInputAttachmentKindImage,
	}
}

type recordingQueueStore struct {
	enqueueCalls int
}

func (s *recordingQueueStore) EnqueueSessionInput(
	_ context.Context,
	req store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, int, error) {
	s.enqueueCalls++
	return store.SessionInputQueueEntry{ID: req.ID, SessionID: req.SessionID, Attachments: req.Attachments}, 1, nil
}

func (s *recordingQueueStore) EnqueueInterruptSessionInput(
	context.Context,
	store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, int, error) {
	return store.SessionInputQueueEntry{}, 0, unusedQueueStoreError()
}

func (s *recordingQueueStore) StageSessionSteer(
	context.Context,
	store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, error) {
	return store.SessionInputQueueEntry{}, unusedQueueStoreError()
}

func (s *recordingQueueStore) ListPendingSessionInputs(
	context.Context,
	string,
) ([]store.SessionInputQueueEntry, error) {
	return nil, unusedQueueStoreError()
}

func (s *recordingQueueStore) ReplaceSessionInput(
	context.Context,
	string,
	string,
	store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	return store.SessionInputQueueEntry{}, false, unusedQueueStoreError()
}

func (s *recordingQueueStore) PromoteSessionInputToSteer(
	context.Context,
	string,
	string,
	store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	return store.SessionInputQueueEntry{}, false, unusedQueueStoreError()
}

func (s *recordingQueueStore) ClaimNextSessionInput(
	context.Context,
	string,
	time.Time,
) (store.SessionInputQueueEntry, bool, error) {
	return store.SessionInputQueueEntry{}, false, unusedQueueStoreError()
}

func (s *recordingQueueStore) ClaimSelectedSessionInput(
	context.Context, string, string, time.Time, ...string,
) (store.SessionInputQueueEntry, bool, error) {
	return store.SessionInputQueueEntry{}, false, unusedQueueStoreError()
}

func (s *recordingQueueStore) PeekNextSessionInput(
	context.Context,
	string,
	...string,
) (store.SessionInputQueueEntry, bool, error) {
	return store.SessionInputQueueEntry{}, false, unusedQueueStoreError()
}

func (s *recordingQueueStore) GetSessionInputQueueEntry(
	context.Context,
	string,
	string,
) (store.SessionInputQueueEntry, error) {
	return store.SessionInputQueueEntry{}, unusedQueueStoreError()
}

func (s *recordingQueueStore) MarkSessionInputSent(context.Context, string, string, time.Time) error {
	return unusedQueueStoreError()
}

func (s *recordingQueueStore) ReleaseSessionInput(context.Context, string, string, time.Time) error {
	return unusedQueueStoreError()
}

func (s *recordingQueueStore) MarkSessionInputFailed(context.Context, string, string, string, time.Time) error {
	return unusedQueueStoreError()
}

func (s *recordingQueueStore) CancelSessionInput(
	context.Context,
	string,
	string,
	time.Time,
) (store.SessionInputQueueEntry, error) {
	return store.SessionInputQueueEntry{}, unusedQueueStoreError()
}

func (s *recordingQueueStore) CancelPendingSessionInputs(
	context.Context,
	string,
	int64,
	time.Time,
) (int, error) {
	return 0, unusedQueueStoreError()
}

func (s *recordingQueueStore) AdvanceSessionInputGeneration(context.Context, string, time.Time) (int64, error) {
	return 0, unusedQueueStoreError()
}

func (s *recordingQueueStore) CurrentSessionInputGeneration(context.Context, string) (int64, error) {
	return 0, unusedQueueStoreError()
}

func (s *recordingQueueStore) SessionInputQueueSummary(
	context.Context,
	string,
) (store.SessionInputQueueSummary, error) {
	return store.SessionInputQueueSummary{}, unusedQueueStoreError()
}

func unusedQueueStoreError() error {
	return errors.New("inputqueue: unused store method")
}

var _ store.SessionInputQueueStore = (*recordingQueueStore)(nil)

// Invariant: queued input persists the mentions and human ingress admission verified, and a replacement
// carries the replacer's verified mentions and authorship rather than the replaced row's.
func TestServiceMentionCarriage(t *testing.T) {
	t.Parallel()

	admitted := []mention.Mention{{
		Kind: mention.KindFolder, Token: "@src", Target: "src/", Label: "src/", Start: 5, End: 9,
	}}
	const encoded = `[{"kind":"folder","token":"@src","target":"src/","label":"src/","start":5,"end":9}]`

	t.Run("Should encode admitted mentions and human ingress on a queue insert", func(t *testing.T) {
		t.Parallel()

		service := newTestQueueService(t)
		insert, err := service.PrepareQueue(InputRequest{
			SessionID: "sess-mentions", Text: "read @src", Mentions: admitted, HumanIngress: true,
		})
		if err != nil {
			t.Fatalf("PrepareQueue() error = %v", err)
		}
		if insert.MentionsJSON != encoded || !insert.HumanIngress {
			t.Fatalf(
				"insert mentions = %s human = %v, want %s and true",
				insert.MentionsJSON,
				insert.HumanIngress,
				encoded,
			)
		}
		decoded, err := DecodeMentions(insert.MentionsJSON)
		if err != nil || len(decoded) != 1 || decoded[0] != admitted[0] {
			t.Fatalf("DecodeMentions() = %#v, %v; want the admitted mention", decoded, err)
		}
		plain, err := service.PrepareQueue(InputRequest{SessionID: "sess-mentions", Text: "plain"})
		if err != nil || plain.MentionsJSON != store.EmptyMentionsJSON || plain.HumanIngress ||
			HasMentions(plain.MentionsJSON) {
			t.Fatalf("plain insert = %s human = %v, %v; want [] and false", plain.MentionsJSON, plain.HumanIngress, err)
		}
	})

	t.Run("Should carry the replacement's verified mentions and authorship", func(t *testing.T) {
		t.Parallel()

		source := store.SessionInputQueueEntry{
			ID: "inq-source", SessionID: "sess-mutate", Text: "old @a.go", MentionsJSON: `[{"kind":"file"}]`,
			Mode: store.SessionInputQueueModeQueue, Delivery: store.SessionInputDeliveryAfterTurn,
			Status: store.SessionInputQueueStatusQueued, HumanIngress: false,
		}
		queueStore := newMutationQueueStore(source)
		service := newTestMutationService(t, queueStore)
		if _, _, err := service.Replace(t.Context(), "sess-mutate", "inq-source", "read @src", "msg-replace",
			"idem-replace", nil, MentionAdmission{Mentions: admitted, HumanIngress: true},
		); err != nil {
			t.Fatalf("Replace() error = %v", err)
		}
		if queueStore.replaced == nil || queueStore.replaced.MentionsJSON != encoded ||
			!queueStore.replaced.HumanIngress {
			t.Fatalf("replacement = %#v, want the replacer's mentions and human ingress", queueStore.replaced)
		}
	})
}
