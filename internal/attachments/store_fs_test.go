package attachments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFilesystemAttachmentStoreRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("Should put open stat and delete one attachment", func(t *testing.T) {
		t.Parallel()

		store := openTestAttachmentStore(
			t,
			filepath.Join(t.TempDir(), "session-attachments"),
			testAttachmentRetention(),
		)
		payload := encodeTestPNG(t, 2, 2)

		ref, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "shot.png", Data: payload,
		})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		if ref.ID == "" || ref.URI == "" || ref.SHA256 == "" || ref.Bytes != int64(len(payload)) {
			t.Fatalf("Put() ref = %#v, want a complete identity", ref)
		}
		if ref.MIMEType != MIMEImagePNG || ref.Kind != KindImage || ref.Width != 2 || ref.Height != 2 {
			t.Fatalf("Put() ref metadata = %#v", ref)
		}
		for _, path := range []string{
			store.contentPath("ws_a", "sess_1", ref.ID),
			metaPath(store.contentPath("ws_a", "sess_1", ref.ID)),
		} {
			info, statErr := os.Stat(path)
			if statErr != nil {
				t.Fatalf("Stat(%q) error = %v", path, statErr)
			}
			if got := info.Mode().Perm(); got != attachmentFileMode {
				t.Fatalf("mode(%q) = %o, want %o", path, got, attachmentFileMode)
			}
		}

		stat, err := store.Stat(t.Context(), "ws_a", "sess_1", ref.ID)
		if err != nil {
			t.Fatalf("Stat() error = %v", err)
		}
		if stat != ref {
			t.Fatalf("Stat() = %#v, want %#v", stat, ref)
		}

		reader, opened, err := store.Open(t.Context(), "ws_a", "sess_1", ref.ID)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		body, err := io.ReadAll(reader)
		if closeErr := reader.Close(); closeErr != nil {
			t.Fatalf("Close() error = %v", closeErr)
		}
		if err != nil {
			t.Fatalf("ReadAll() error = %v", err)
		}
		if opened != ref || !bytes.Equal(body, payload) {
			t.Fatalf("Open() = %#v %q, want %#v original bytes", opened, body, ref)
		}

		foreign, err := store.Stat(t.Context(), "ws_b", "sess_1", ref.ID)
		if !errors.Is(err, ErrNotFound) || foreign != (AttachmentRef{}) {
			t.Fatalf("Stat(foreign workspace) = %#v, %v, want not found", foreign, err)
		}
		foreignReader, _, err := store.Open(t.Context(), "ws_b", "sess_1", ref.ID)
		if foreignReader != nil {
			if err := foreignReader.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Open(foreign workspace) error = %v, want not found", err)
		}

		if err := store.Delete(t.Context(), "ws_a", "sess_1", ref.ID); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if _, err := store.Stat(t.Context(), "ws_a", "sess_1", ref.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Stat() after delete error = %v, want not found", err)
		}
	})

	t.Run("Should return the existing ref when the same digest is put again", func(t *testing.T) {
		t.Parallel()

		store := openTestAttachmentStore(
			t,
			filepath.Join(t.TempDir(), "session-attachments"),
			testAttachmentRetention(),
		)
		payload := []byte("same markdown body")

		first, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.md", Data: payload,
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		second, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "other.md", Data: payload,
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}
		if first.ID != second.ID || first.SHA256 != second.SHA256 {
			t.Fatalf("Put(idempotent) = %#v, want %#v", second, first)
		}
		if first.Name != "notes.md" || second.Name != "notes.md" {
			t.Fatalf("Put(idempotent) names = %q %q, want original name", first.Name, second.Name)
		}
	})
}

func TestFilesystemAttachmentStorePathSanitization(t *testing.T) {
	t.Parallel()

	store := openTestAttachmentStore(t, filepath.Join(t.TempDir(), "session-attachments"), testAttachmentRetention())
	payload := []byte("plain notes")

	cases := []struct {
		name        string
		workspaceID string
		sessionID   string
		id          string
	}{
		{name: "Should reject a parent-directory workspace", workspaceID: "../escape", sessionID: "sess_1"},
		{name: "Should reject a slashed session id", workspaceID: "ws_a", sessionID: "sess/1"},
		{name: "Should reject a dotted traversal session", workspaceID: "ws_a", sessionID: ".."},
		{name: "Should reject a blank workspace", workspaceID: " ", sessionID: "sess_1"},
		{name: "Should reject a traversal attachment id", workspaceID: "ws_a", sessionID: "sess_1", id: "../att_x"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.id == "" {
				_, err := store.Put(t.Context(), PutRequest{
					WorkspaceID: tc.workspaceID, SessionID: tc.sessionID, Name: "notes.txt", Data: payload,
				})
				if !errors.Is(err, ErrInvalidID) {
					t.Fatalf("Put() error = %v, want invalid id", err)
				}
				return
			}
			_, err := store.Stat(t.Context(), tc.workspaceID, tc.sessionID, tc.id)
			if !errors.Is(err, ErrInvalidID) {
				t.Fatalf("Stat() error = %v, want invalid id", err)
			}
		})
	}
}

func TestFilesystemAttachmentStoreSizeLimit(t *testing.T) {
	t.Parallel()

	t.Run("Should reject a payload over the configured per-file ceiling", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join(t.TempDir(), "session-attachments")
		store, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
			Root: root, Retention: testAttachmentRetention(),
			Limits: StoreLimits{MaxFileBytes: 4, AllowedMIME: DefaultAllowedMIMEs()},
		})
		if err != nil {
			t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
		}
		_, err = store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: []byte("hello"),
		})
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("Put() error = %v, want too large", err)
		}
	})

	t.Run("Should reject a payload larger than the total retention budget", func(t *testing.T) {
		t.Parallel()

		retention := testAttachmentRetention()
		retention.MaxBytes = 4
		store, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
			Root: filepath.Join(t.TempDir(), "session-attachments"), Retention: retention,
			Limits: StoreLimits{MaxFileBytes: 8, AllowedMIME: DefaultAllowedMIMEs()},
		})
		if err != nil {
			t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
		}
		_, err = store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: []byte("hello"),
		})
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("Put() error = %v, want too large", err)
		}
	})

	t.Run("Should reject MIME outside the configured allowlist", func(t *testing.T) {
		t.Parallel()

		store, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
			Root: filepath.Join(t.TempDir(), "session-attachments"), Retention: testAttachmentRetention(),
			Limits: StoreLimits{MaxFileBytes: 1024, AllowedMIME: []string{MIMETextPlain}},
		})
		if err != nil {
			t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
		}
		_, err = store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.md", Data: []byte("# notes"),
		})
		if !errors.Is(err, ErrUnsupportedMIME) {
			t.Fatalf("Put() error = %v, want unsupported MIME", err)
		}
	})
}

func TestFilesystemAttachmentStoreRedactsPersistedFilename(t *testing.T) {
	t.Parallel()

	t.Run("Should redact sensitive values from persisted filenames", func(t *testing.T) {
		t.Parallel()

		store := openTestAttachmentStore(
			t,
			filepath.Join(t.TempDir(), "session-attachments"),
			testAttachmentRetention(),
		)
		const leakedName = "token=attachment-name-secret compozy_claim_attachment_123.txt"

		stored, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: leakedName, Data: []byte("plain notes"),
		})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		if strings.Contains(stored.Name, "attachment-name-secret") ||
			strings.Contains(stored.Name, "compozy_claim_attachment_123") {
			t.Fatalf("Put() Name = %q, leaked filename credentials", stored.Name)
		}
		reopened, err := store.Stat(t.Context(), "ws_a", "sess_1", stored.ID)
		if err != nil {
			t.Fatalf("Stat() error = %v", err)
		}
		if reopened.Name != stored.Name {
			t.Fatalf("Stat() Name = %q, want persisted redacted name %q", reopened.Name, stored.Name)
		}
	})
}

func TestOpenFilesystemAttachmentStoreValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		root        string
		retention   AttachmentRetention
		limits      StoreLimits
		wantMessage string
	}{
		{
			name:        "Should reject an empty root",
			retention:   testAttachmentRetention(),
			limits:      testAttachmentLimits(),
			wantMessage: "attachment root is required",
		},
		{
			name: "Should reject invalid retention",
			root: filepath.Join(t.TempDir(), "invalid-retention"),
			retention: AttachmentRetention{
				MaxCount: 0,
				MaxBytes: 1024,
				MaxAge:   time.Hour,
			},
			limits:      testAttachmentLimits(),
			wantMessage: "attachment max count must be greater than zero: 0",
		},
		{
			name:        "Should reject a non-positive file limit",
			root:        filepath.Join(t.TempDir(), "invalid-file-limit"),
			retention:   testAttachmentRetention(),
			limits:      StoreLimits{AllowedMIME: DefaultAllowedMIMEs()},
			wantMessage: "attachment max_file_bytes must be greater than zero: 0",
		},
		{
			name:        "Should reject an empty MIME allowlist",
			root:        filepath.Join(t.TempDir(), "empty-allowlist"),
			retention:   testAttachmentRetention(),
			limits:      StoreLimits{MaxFileBytes: 1024},
			wantMessage: "attachment allowed_mime must not be empty",
		},
		{
			name:      "Should reject a MIME outside the v1 allowlist",
			root:      filepath.Join(t.TempDir(), "unsupported-allowlist"),
			retention: testAttachmentRetention(),
			limits: StoreLimits{
				MaxFileBytes: 1024,
				AllowedMIME:  []string{"image/gif"},
			},
			wantMessage: "attachments: unsupported mime type \"image/gif\"",
		},
		{
			name:      "Should reject duplicate MIME entries after normalization",
			root:      filepath.Join(t.TempDir(), "duplicate-allowlist"),
			retention: testAttachmentRetention(),
			limits: StoreLimits{
				MaxFileBytes: 1024,
				AllowedMIME:  []string{MIMETextPlain, " TEXT/PLAIN "},
			},
			wantMessage: "attachment allowed_mime duplicates \"text/plain\"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
				Root: tc.root, Retention: tc.retention, Limits: tc.limits,
			}); err == nil || !strings.Contains(err.Error(), tc.wantMessage) {
				t.Fatalf(
					"OpenFilesystemAttachmentStore() error = %v, want validation detail %q",
					err,
					tc.wantMessage,
				)
			}
		})
	}
}

func TestFilesystemAttachmentStoreRetention(t *testing.T) {
	t.Parallel()

	t.Run("Should evict the oldest attachment by count", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 14, 4, 0, 0, 0, time.UTC)
		retention := testAttachmentRetention()
		retention.MaxCount = 2
		store := openTestAttachmentStore(t, filepath.Join(t.TempDir(), "session-attachments"), retention)
		store.now = func() time.Time { return now }
		first, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "a.txt", Data: []byte("first"),
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		now = now.Add(time.Second)
		second, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "b.txt", Data: []byte("second"),
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}
		now = now.Add(time.Second)
		third, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "c.txt", Data: []byte("third"),
		})
		if err != nil {
			t.Fatalf("Put(third) error = %v", err)
		}
		assertAttachmentMissing(t, store, "ws_a", "sess_1", first.ID)
		assertAttachmentPresent(t, store, "ws_a", "sess_1", second.ID)
		assertAttachmentPresent(t, store, "ws_a", "sess_1", third.ID)
	})

	t.Run("Should enforce bytes and age across session directories", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 14, 4, 0, 0, 0, time.UTC)
		retention := testAttachmentRetention()
		retention.MaxBytes = 9
		retention.MaxAge = time.Hour
		store := openTestAttachmentStore(t, filepath.Join(t.TempDir(), "session-attachments"), retention)
		store.now = func() time.Time { return now }
		old, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "old.txt", Data: []byte("12345"),
		})
		if err != nil {
			t.Fatalf("Put(old) error = %v", err)
		}
		now = now.Add(time.Second)
		current, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_b", SessionID: "sess_2", Name: "new.txt", Data: []byte("67890"),
		})
		if err != nil {
			t.Fatalf("Put(current) error = %v", err)
		}
		assertAttachmentMissing(t, store, "ws_a", "sess_1", old.ID)
		assertAttachmentPresent(t, store, "ws_b", "sess_2", current.ID)

		now = now.Add(time.Hour + time.Second)
		assertAttachmentMissing(t, store, "ws_b", "sess_2", current.ID)
	})

	t.Run("Should replace an expired attachment when the same bytes are put again", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 14, 6, 0, 0, 0, time.UTC)
		retention := testAttachmentRetention()
		retention.MaxAge = time.Hour
		store := openTestAttachmentStore(t, filepath.Join(t.TempDir(), "session-attachments"), retention)
		store.now = func() time.Time { return now }
		payload := []byte("same retained content")
		first, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: payload,
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}

		now = now.Add(retention.MaxAge + time.Second)
		second, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: payload,
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}
		if second.ID != first.ID {
			t.Fatalf("Put(second).ID = %q, want content-addressed ID %q", second.ID, first.ID)
		}
		if !second.CreatedAt.Equal(now) {
			t.Fatalf("Put(second).CreatedAt = %s, want %s", second.CreatedAt, now)
		}
	})

	t.Run("Should refresh pins again before reserving capacity for a new attachment", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, time.August, 14, 7, 0, 0, 0, time.UTC)
		retention := testAttachmentRetention()
		retention.MaxCount = 2
		retention.MaxAge = time.Hour
		store := openTestAttachmentStore(t, filepath.Join(t.TempDir(), "session-attachments"), retention)
		store.now = func() time.Time { return now }
		// The expired sibling makes the first pass of the upload read the pins of the session.
		expired, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_queued", Name: "expired.txt", Data: []byte("expired"),
		})
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(retention.MaxAge)
		retained, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_queued", Name: "queued.txt", Data: []byte("queued"),
		})
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
		store.retention.MaxCount = 1
		reads := 0
		store.retentionPins = retentionPinSourceFunc(func(context.Context, string) (map[string]struct{}, error) {
			reads++
			if reads == 1 {
				return nil, nil
			}
			return map[string]struct{}{retained.ID: {}}, nil
		})
		_, err = store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_new", Name: "new.txt", Data: []byte("new"),
		})
		if !errors.Is(err, ErrPersistence) {
			t.Fatalf("Put() error = %v, want pinned capacity rejection", err)
		}
		assertAttachmentPresent(t, store, "ws_a", "sess_queued", retained.ID)
		assertAttachmentMissing(t, store, "ws_a", "sess_queued", expired.ID)
	})

	t.Run("Should preserve pending-input pins until the queue releases them", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 14, 8, 0, 0, 0, time.UTC)
		retention := testAttachmentRetention()
		retention.MaxAge = time.Hour
		pins := &testRetentionPinSource{bySession: map[string]map[string]struct{}{}}
		store := openTestAttachmentStoreWithPins(t, filepath.Join(t.TempDir(), "session-attachments"), retention, pins)
		store.now = func() time.Time { return now }
		ref, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_queued", Name: "queued.txt", Data: []byte("queued"),
		})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		pins.bySession["sess_queued"] = map[string]struct{}{ref.ID: {}}
		now = now.Add(2 * time.Hour)
		if err := store.Sweep(t.Context()); err != nil {
			t.Fatalf("Sweep(pinned) error = %v", err)
		}
		assertAttachmentPresent(t, store, "ws_a", "sess_queued", ref.ID)

		pins.bySession["sess_queued"] = map[string]struct{}{}
		if err := store.Sweep(t.Context()); err != nil {
			t.Fatalf("Sweep(released) error = %v", err)
		}
		assertAttachmentMissing(t, store, "ws_a", "sess_queued", ref.ID)
	})
}

func TestFilesystemAttachmentStoreFailureCleanup(t *testing.T) {
	t.Parallel()

	t.Run("Should remove published files when the writer reports failure", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join(t.TempDir(), "session-attachments")
		store := openTestAttachmentStore(t, root, testAttachmentRetention())
		store.writeFile = func(path string, content []byte, perm os.FileMode) error {
			if writeErr := os.WriteFile(path, content, perm); writeErr != nil {
				return writeErr
			}
			return errors.New("injected sync failure")
		}
		_, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: []byte("payload"),
		})
		if !errors.Is(err, ErrPersistence) || !strings.Contains(err.Error(), "injected sync failure") {
			t.Fatalf("Put() error = %v, want typed injected persistence failure", err)
		}
		matches, globErr := filepath.Glob(filepath.Join(root, "*", "*", "att_*"))
		if globErr != nil {
			t.Fatalf("Glob() error = %v", globErr)
		}
		if len(matches) != 0 {
			t.Fatalf("published attachments after failure = %#v, want none", matches)
		}
	})

	t.Run("Should recover incomplete attachment pairs when reopening", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join(t.TempDir(), "session-attachments")
		sessionPath := filepath.Join(root, "ws_a", "sess_1")
		if err := os.MkdirAll(sessionPath, 0o700); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		content := []byte("interrupted publish content")
		contentPath := filepath.Join(sessionPath, attachmentID(content))
		if err := os.WriteFile(contentPath, content, attachmentFileMode); err != nil {
			t.Fatalf("WriteFile(content) error = %v", err)
		}
		orphanMetaPath := metaPath(filepath.Join(sessionPath, attachmentID([]byte("interrupted deletion metadata"))))
		if err := os.WriteFile(orphanMetaPath, []byte("{}"), attachmentFileMode); err != nil {
			t.Fatalf("WriteFile(sidecar) error = %v", err)
		}

		store, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
			Root: root, Retention: testAttachmentRetention(), Limits: testAttachmentLimits(),
		})
		if err != nil {
			t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
		}
		for _, path := range []string{contentPath, metaPath(contentPath), orphanMetaPath} {
			if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("Lstat(%q) error = %v, want missing recovered artifact", path, statErr)
			}
		}
		if _, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: content,
		}); err != nil {
			t.Fatalf("Put() error = %v, want usable recovered store", err)
		}
	})
}

func TestFilesystemAttachmentStoreMetadataIntegrity(t *testing.T) {
	t.Parallel()

	t.Run("Should leave full content verification to requested-object reads", func(t *testing.T) {
		t.Parallel()

		store := openTestAttachmentStore(
			t,
			filepath.Join(t.TempDir(), "session-attachments"),
			testAttachmentRetention(),
		)
		ref, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: []byte("payload"),
		})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		contentPath := store.contentPath("ws_a", "sess_1", ref.ID)
		if err := os.WriteFile(contentPath, []byte("tamper!"), attachmentFileMode); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		if err := store.Sweep(t.Context()); err != nil {
			t.Fatalf("Sweep() error = %v, want sidecar-only retention accounting", err)
		}
		assertCorruptAttachment(t, store, "ws_a", "sess_1", ref.ID)
	})

	t.Run("Should reject a sidecar whose byte count differs from content", func(t *testing.T) {
		t.Parallel()

		store := openTestAttachmentStore(
			t,
			filepath.Join(t.TempDir(), "session-attachments"),
			testAttachmentRetention(),
		)
		ref, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: []byte("payload"),
		})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		sidecarPath := metaPath(store.contentPath("ws_a", "sess_1", ref.ID))
		encoded, err := os.ReadFile(sidecarPath)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		var meta attachmentMeta
		if err := json.Unmarshal(encoded, &meta); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		meta.Bytes++
		encoded, err = json.Marshal(meta)
		if err != nil {
			t.Fatalf("Marshal() error = %v", err)
		}
		if err := os.WriteFile(sidecarPath, encoded, attachmentFileMode); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		assertCorruptAttachment(t, store, "ws_a", "sess_1", ref.ID)
	})

	t.Run("Should reject a symlink sidecar", func(t *testing.T) {
		t.Parallel()

		store := openTestAttachmentStore(
			t,
			filepath.Join(t.TempDir(), "session-attachments"),
			testAttachmentRetention(),
		)
		ref, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_1", Name: "notes.txt", Data: []byte("payload"),
		})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		sidecarPath := metaPath(store.contentPath("ws_a", "sess_1", ref.ID))
		targetPath := filepath.Join(t.TempDir(), "outside.json")
		if err := os.WriteFile(targetPath, []byte("{}"), attachmentFileMode); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		if err := os.Remove(sidecarPath); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if err := os.Symlink(targetPath, sidecarPath); err != nil {
			t.Fatalf("Symlink() error = %v", err)
		}
		assertCorruptAttachment(t, store, "ws_a", "sess_1", ref.ID)
	})
}

func TestFilesystemAttachmentStoreIsolatesFailures(t *testing.T) {
	t.Parallel()

	damages := []struct {
		name   string
		damage func(t *testing.T, contentPath string)
	}{
		{
			name: "Should keep the other attachments available beside a sidecar that does not match",
			damage: func(t *testing.T, contentPath string) {
				t.Helper()
				if err := os.WriteFile(metaPath(contentPath), []byte("{}"), attachmentFileMode); err != nil {
					t.Fatalf("WriteFile(sidecar) error = %v", err)
				}
			},
		},
		{
			name: "Should keep the other attachments available beside an unreadable sidecar",
			damage: func(t *testing.T, contentPath string) {
				t.Helper()
				if err := os.WriteFile(metaPath(contentPath), []byte("{"), attachmentFileMode); err != nil {
					t.Fatalf("WriteFile(sidecar) error = %v", err)
				}
			},
		},
		{
			name: "Should keep the other attachments available beside a symlink",
			damage: func(t *testing.T, contentPath string) {
				t.Helper()
				target := filepath.Join(t.TempDir(), "outside")
				if err := os.Rename(contentPath, target); err != nil {
					t.Fatalf("Rename(content) error = %v", err)
				}
				if err := os.Symlink(target, contentPath); err != nil {
					t.Fatalf("Symlink() error = %v", err)
				}
			},
		},
	}
	for _, tc := range damages {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := filepath.Join(t.TempDir(), "session-attachments")
			store := openTestAttachmentStore(t, root, testAttachmentRetention())
			damaged, err := store.Put(t.Context(), PutRequest{
				WorkspaceID: "ws_a", SessionID: "sess_1", Name: "damaged.txt", Data: []byte("damaged"),
			})
			if err != nil {
				t.Fatalf("Put(damaged) error = %v", err)
			}
			healthy, err := store.Put(t.Context(), PutRequest{
				WorkspaceID: "ws_a", SessionID: "sess_1", Name: "healthy.txt", Data: []byte("healthy"),
			})
			if err != nil {
				t.Fatalf("Put(healthy) error = %v", err)
			}
			tc.damage(t, store.contentPath("ws_a", "sess_1", damaged.ID))

			var logs bytes.Buffer
			reopened, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
				Root: root, Retention: testAttachmentRetention(), Limits: testAttachmentLimits(),
				Logger: slog.New(slog.NewTextHandler(&logs, nil)),
			})
			if err != nil {
				t.Fatalf("OpenFilesystemAttachmentStore() error = %v, want an open store", err)
			}
			if err := reopened.Sweep(t.Context()); err != nil {
				t.Fatalf("Sweep() error = %v, want retention for the healthy attachments", err)
			}
			assertAttachmentPresent(t, reopened, "ws_a", "sess_1", healthy.ID)
			uploaded, err := reopened.Put(t.Context(), PutRequest{
				WorkspaceID: "ws_b", SessionID: "sess_2", Name: "later.txt", Data: []byte("later"),
			})
			if err != nil {
				t.Fatalf("Put(later) error = %v", err)
			}
			assertAttachmentPresent(t, reopened, "ws_b", "sess_2", uploaded.ID)
			assertCorruptAttachment(t, reopened, "ws_a", "sess_1", damaged.ID)
			if warned := strings.Count(logs.String(), damaged.ID); warned != 1 {
				t.Fatalf("warnings for the damaged attachment = %d, want 1:\n%s", warned, logs.String())
			}
		})
	}

	t.Run("Should keep a session whose pins are unreadable and serve the others", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 14, 9, 0, 0, 0, time.UTC)
		retention := testAttachmentRetention()
		retention.MaxAge = time.Hour
		root := filepath.Join(t.TempDir(), "session-attachments")
		store := openTestAttachmentStore(t, root, retention)
		store.now = func() time.Time { return now }
		unreadable, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_unreadable", Name: "a.txt", Data: []byte("unreadable pins"),
		})
		if err != nil {
			t.Fatalf("Put(unreadable) error = %v", err)
		}
		expired, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_expired", Name: "b.txt", Data: []byte("expired"),
		})
		if err != nil {
			t.Fatalf("Put(expired) error = %v", err)
		}
		now = now.Add(retention.MaxAge + time.Second)
		pinErr := errors.New("queue is unreadable")
		store.retentionPins = retentionPinSourceFunc(
			func(_ context.Context, sessionID string) (map[string]struct{}, error) {
				if sessionID == "sess_unreadable" {
					return nil, pinErr
				}
				return nil, nil
			},
		)
		current, err := store.Put(t.Context(), PutRequest{
			WorkspaceID: "ws_a", SessionID: "sess_current", Name: "c.txt", Data: []byte("current"),
		})
		if err != nil {
			t.Fatalf("Put(current) error = %v, want an upload beside the unreadable session", err)
		}
		if err := store.Sweep(t.Context()); !errors.Is(err, pinErr) {
			t.Fatalf("Sweep() error = %v, want the pin failure", err)
		}
		assertAttachmentPresent(t, store, "ws_a", "sess_current", current.ID)
		assertAttachmentMissing(t, store, "ws_a", "sess_expired", expired.ID)
		if _, err := os.Stat(store.contentPath("ws_a", "sess_unreadable", unreadable.ID)); err != nil {
			t.Fatalf("Stat(content with unreadable pins) error = %v, want a kept file", err)
		}

		reopened, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
			Root: root, Retention: retention, Limits: testAttachmentLimits(),
			RetentionPins: store.retentionPins, Logger: slog.New(slog.DiscardHandler),
		})
		if err != nil || reopened == nil {
			t.Fatalf("OpenFilesystemAttachmentStore() = %v, %v, want an open store", reopened, err)
		}

		store.retention.MaxCount = 2
		staged, err := store.PutStagedBatch(t.Context(), []PutRequest{{
			WorkspaceID: "ws_a", SessionID: "sess_staged", Name: "d.txt", Data: []byte("staged"),
		}})
		if err != nil || len(staged) != 1 {
			t.Fatalf("PutStagedBatch() = %v, %v, want a batch beside the unreadable session", staged, err)
		}
		assertAttachmentPresent(t, store, "ws_a", "sess_staged", staged[0].ID)
		assertAttachmentMissing(t, store, "ws_a", "sess_current", current.ID)

		store.retention.MaxCount = 1
		_, err = store.PutStagedBatch(t.Context(), []PutRequest{{
			WorkspaceID: "ws_a", SessionID: "sess_full", Name: "e.txt", Data: []byte("full"),
		}})
		if !errors.Is(err, ErrTooLarge) || !errors.Is(err, pinErr) {
			t.Fatalf("PutStagedBatch(full) error = %v, want the capacity refusal and the pin failure", err)
		}
		if _, err := os.Stat(store.contentPath("ws_a", "sess_unreadable", unreadable.ID)); err != nil {
			t.Fatalf("Stat(content after staged batches) error = %v, want a kept file", err)
		}
	})
}

func openTestAttachmentStore(
	t *testing.T,
	root string,
	retention AttachmentRetention,
) *FilesystemAttachmentStore {
	return openTestAttachmentStoreWithPins(t, root, retention, nil)
}

func openTestAttachmentStoreWithPins(
	t *testing.T,
	root string,
	retention AttachmentRetention,
	retentionPins RetentionPinSource,
) *FilesystemAttachmentStore {
	t.Helper()
	store, err := OpenFilesystemAttachmentStore(t.Context(), FilesystemStoreConfig{
		Root: root, Retention: retention, Limits: testAttachmentLimits(), RetentionPins: retentionPins,
	})
	if err != nil {
		t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
	}
	return store
}

func testAttachmentRetention() AttachmentRetention {
	return AttachmentRetention{MaxCount: 20, MaxBytes: 1 << 20, MaxAge: 24 * time.Hour}
}

type testRetentionPinSource struct {
	bySession map[string]map[string]struct{}
}

func (s *testRetentionPinSource) PinnedAttachmentIDs(
	_ context.Context,
	sessionID string,
) (map[string]struct{}, error) {
	return s.bySession[sessionID], nil
}

func testAttachmentLimits() StoreLimits {
	return StoreLimits{MaxFileBytes: 1 << 20, AllowedMIME: DefaultAllowedMIMEs()}
}

func assertCorruptAttachment(t *testing.T, store Store, workspaceID, sessionID, id string) {
	t.Helper()
	if _, err := store.Stat(t.Context(), workspaceID, sessionID, id); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Stat() error = %v, want corrupt", err)
	}
	reader, _, err := store.Open(t.Context(), workspaceID, sessionID, id)
	if reader != nil {
		if closeErr := reader.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open() error = %v, want corrupt", err)
	}
}

func assertAttachmentMissing(
	t *testing.T,
	store Store,
	workspaceID string,
	sessionID string,
	id string,
) {
	t.Helper()
	_, err := store.Stat(t.Context(), workspaceID, sessionID, id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stat(%q) error = %v, want not found", id, err)
	}
}

func assertAttachmentPresent(
	t *testing.T,
	store Store,
	workspaceID string,
	sessionID string,
	id string,
) {
	t.Helper()
	if _, err := store.Stat(t.Context(), workspaceID, sessionID, id); err != nil {
		t.Fatalf("Stat(%q) error = %v, want retained attachment", id, err)
	}
}

func TestFilesystemAttachmentStoreUserScope(t *testing.T) {
	t.Parallel()
	t.Run("Should store and remove a User session's attachments under the reserved User directory", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "session-attachments")
		store := openTestAttachmentStore(t, root, testAttachmentRetention())
		ref, err := store.Put(
			t.Context(),
			PutRequest{SessionID: "sess_user", Name: "notes.txt", Data: []byte("plain notes")},
		)
		if err != nil {
			t.Fatalf("Put(User) error = %v", err)
		}
		if _, err := store.Stat(t.Context(), "", "sess_user", ref.ID); err != nil {
			t.Fatalf("Stat(User) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(root, userScopeAttachmentDir, "sess_user", ref.ID)); err != nil {
			t.Fatalf("User attachment not under %q: %v", userScopeAttachmentDir, err)
		}
		lease, err := store.AcquireScopeLease(t.Context(), "", "sess_user")
		if err != nil {
			t.Fatalf("AcquireScopeLease(User) error = %v, want session removal to proceed", err)
		}
		lease.Release()
	})
}

func BenchmarkFilesystemAttachmentStorePutRetained(b *testing.B) {
	for _, count := range []int{128, 512} {
		b.Run(fmt.Sprintf("retained_%d", count), func(b *testing.B) {
			root := filepath.Join(b.TempDir(), "attachments")
			retention := testAttachmentRetention()
			retention.MaxCount = count
			store, err := OpenFilesystemAttachmentStore(b.Context(), FilesystemStoreConfig{
				Root: root, Retention: retention, Limits: testAttachmentLimits(),
			})
			if err != nil {
				b.Fatal(err)
			}
			now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return now }
			for index := range count {
				data := fmt.Appendf(nil, "retained content %d", index)
				id := attachmentID(data)
				directory := filepath.Join(root, "ws_bench", fmt.Sprintf("sess_%d", index))
				if err := os.MkdirAll(directory, attachmentDirMode); err != nil {
					b.Fatal(err)
				}
				meta := store.newAttachmentMeta(
					PutRequest{Name: "notes.txt", Data: data},
					id,
					MIMETextPlain,
					KindFile,
					0,
					0,
				)
				encoded, err := json.Marshal(meta)
				if err != nil {
					b.Fatal(err)
				}
				path := filepath.Join(directory, id)
				if err := os.WriteFile(path, data, attachmentFileMode); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(metaPath(path), encoded, attachmentFileMode); err != nil {
					b.Fatal(err)
				}
			}
			if err := store.Sweep(b.Context()); err != nil {
				b.Fatal(err)
			}
			now = now.Add(time.Minute)
			index := 0
			b.ReportAllocs()
			for b.Loop() {
				_, err := store.Put(b.Context(), PutRequest{
					WorkspaceID: "ws_bench", SessionID: "sess_fresh", Name: "new.txt",
					Data: fmt.Appendf(nil, "new content %d", index),
				})
				if err != nil {
					b.Fatal(err)
				}
				index++
			}
		})
	}
}

func BenchmarkFilesystemAttachmentStoreRead(b *testing.B) {
	for _, size := range []int{64 << 10, 4 << 20} {
		for _, method := range []string{"Stat", "Open"} {
			b.Run(fmt.Sprintf("%s_%d", method, size), func(b *testing.B) {
				retention := testAttachmentRetention()
				retention.MaxBytes = 16 << 20
				limits := testAttachmentLimits()
				limits.MaxFileBytes = 8 << 20
				store, err := OpenFilesystemAttachmentStore(b.Context(), FilesystemStoreConfig{
					Root: b.TempDir(), Retention: retention, Limits: limits,
				})
				if err != nil {
					b.Fatal(err)
				}
				data := bytes.Repeat([]byte("x"), size)
				copy(data, "%PDF")
				ref, err := store.Put(b.Context(), PutRequest{
					WorkspaceID: "ws_bench", SessionID: "sess_bench", Name: "document.pdf", Data: data,
				})
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if method == "Stat" {
						if _, err := store.Stat(b.Context(), "ws_bench", "sess_bench", ref.ID); err != nil {
							b.Fatal(err)
						}
						continue
					}
					reader, _, err := store.Open(b.Context(), "ws_bench", "sess_bench", ref.ID)
					if err != nil {
						b.Fatal(err)
					}
					if err := reader.Close(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

type retentionPinSourceFunc func(context.Context, string) (map[string]struct{}, error)

func (f retentionPinSourceFunc) PinnedAttachmentIDs(
	ctx context.Context,
	sessionID string,
) (map[string]struct{}, error) {
	return f(ctx, sessionID)
}
