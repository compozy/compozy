package core_test

// Suite: session attachment core handlers
// Invariant: attachment operations require the session to belong to the resolved workspace before storage access.
// Boundary IN: multipart upload, scoped attachment byte reads, and scoped deletion requests.
// Boundary OUT: HTTP/UDS route registration, transport body limits, and CLI behavior.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

type sessionAttachmentFixture struct {
	Engine       *gin.Engine
	Store        *attachmentspkg.FilesystemAttachmentStore
	MaxFileBytes int64
}

func TestSessionAttachmentHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should upload and read attachment bytes with stored metadata", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)
		data := []byte("hello")

		upload := serveSessionAttachmentRequest(t, fixture.Engine, newMultipartAttachmentRequest(
			t,
			http.MethodPost,
			"/api/workspaces/workspace/sessions/sess-1/attachments",
			"notes.txt",
			data,
		))
		if upload.Code != http.StatusCreated {
			t.Fatalf("upload status = %d, want %d; body=%s", upload.Code, http.StatusCreated, upload.Body.String())
		}
		var uploadPayload contract.SessionAttachmentUploadResponse
		testutil.DecodeJSONResponse(t, upload, &uploadPayload)
		ref := uploadPayload.Attachment
		if ref.ID == "" || ref.Name != "notes.txt" || ref.MIMEType != attachmentspkg.MIMETextPlain ||
			ref.Bytes != int64(
				len(data),
			) || ref.SHA256 == "" || ref.Kind != attachmentspkg.KindFile || ref.CreatedAt.IsZero() {
			t.Fatalf("upload attachment = %#v, want complete stored metadata", ref)
		}
		stored, storedRef, err := fixture.Store.Open(t.Context(), "registry-workspace", "sess-1", ref.ID)
		if err != nil {
			t.Fatalf("Store.Open() error = %v", err)
		}
		storedBytes, readErr := io.ReadAll(stored)
		closeErr := stored.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("stored attachment read errors = read:%v close:%v", readErr, closeErr)
		}
		if storedRef.ID != ref.ID || !bytes.Equal(storedBytes, data) {
			t.Fatalf("stored attachment = %#v %q, want id %q bytes %q", storedRef, storedBytes, ref.ID, data)
		}

		read := serveSessionAttachmentRequest(t, fixture.Engine, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/workspaces/workspace/sessions/sess-1/attachments/"+ref.ID+"/bytes",
			http.NoBody,
		))
		if read.Code != http.StatusOK {
			t.Fatalf("read status = %d, want %d; body=%s", read.Code, http.StatusOK, read.Body.String())
		}
		if !bytes.Equal(read.Body.Bytes(), data) {
			t.Fatalf("read body = %q, want %q", read.Body.Bytes(), data)
		}
		if got := read.Header().Get("Content-Type"); got != attachmentspkg.MIMETextPlain {
			t.Fatalf("Content-Type = %q, want %q", got, attachmentspkg.MIMETextPlain)
		}
		if got := read.Header().Get("Content-Length"); got != "5" {
			t.Fatalf("Content-Length = %q, want 5", got)
		}
	})

	// Invariant: an attachment address names its content, so a transcript row that mounts again does
	// not download it again. A missing attachment is never cached.
	t.Run("Should let a private cache keep the immutable bytes", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)
		data := []byte("cached attachment")
		ref, err := fixture.Store.Put(t.Context(), attachmentspkg.PutRequest{
			WorkspaceID: "registry-workspace", SessionID: "sess-1", Name: "notes.txt", Data: data,
		})
		if err != nil {
			t.Fatal(err)
		}
		get := func(id, validator string) *httptest.ResponseRecorder {
			t.Helper()
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/api/workspaces/workspace/sessions/sess-1/attachments/"+id+"/bytes",
				http.NoBody,
			)
			if validator != "" {
				request.Header.Set("If-None-Match", validator)
			}
			return serveSessionAttachmentRequest(t, fixture.Engine, request)
		}

		first := get(ref.ID, "")
		tag := first.Header().Get("ETag")
		if first.Code != http.StatusOK || !bytes.Equal(first.Body.Bytes(), data) || tag != `"`+ref.SHA256+`"` {
			t.Fatalf("read = %d %q with ETag %q, want 200 %q with the digest", first.Code, first.Body, tag, data)
		}
		if got := first.Header().Get("Cache-Control"); got != "private, max-age=31536000, immutable" {
			t.Fatalf("Cache-Control = %q, want a private immutable response", got)
		}
		if got := first.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
		}
		if same := get(ref.ID, tag); same.Code != http.StatusNotModified || same.Body.Len() != 0 {
			t.Fatalf("read with the current validator = %d %q, want an empty 304", same.Code, same.Body)
		}
		if other := get(ref.ID, `"other"`); other.Code != http.StatusOK || !bytes.Equal(other.Body.Bytes(), data) {
			t.Fatalf("read with another validator = %d %q, want 200 %q", other.Code, other.Body, data)
		}
		missing := get("att_"+strings.Repeat("0", 64), "")
		if missing.Code != http.StatusNotFound || missing.Header().Get("Cache-Control") != "" {
			t.Fatalf("missing read = %d with Cache-Control %q, want an uncached 404",
				missing.Code, missing.Header().Get("Cache-Control"))
		}
	})

	t.Run("Should reject an upload over the configured file ceiling", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)
		data := bytes.Repeat([]byte("a"), int(fixture.MaxFileBytes+1))

		response := serveSessionAttachmentRequest(t, fixture.Engine, newMultipartAttachmentRequest(
			t,
			http.MethodPost,
			"/api/workspaces/workspace/sessions/sess-1/attachments",
			"large.txt",
			data,
		))
		if response.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf(
				"oversized status = %d, want %d; body=%s",
				response.Code,
				http.StatusRequestEntityTooLarge,
				response.Body.String(),
			)
		}
		if !strings.Contains(response.Body.String(), "max_file_bytes") ||
			!strings.Contains(response.Body.String(), "64") {
			t.Fatalf("oversized body = %q, want actionable configured limit", response.Body.String())
		}
	})

	t.Run("Should reject an unsupported sniffed MIME type", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)

		response := serveSessionAttachmentRequest(t, fixture.Engine, newMultipartAttachmentRequest(
			t,
			http.MethodPost,
			"/api/workspaces/workspace/sessions/sess-1/attachments",
			"payload.bin",
			[]byte{0, 1, 2},
		))
		if response.Code != http.StatusUnsupportedMediaType {
			t.Fatalf(
				"unsupported MIME status = %d, want %d; body=%s",
				response.Code,
				http.StatusUnsupportedMediaType,
				response.Body.String(),
			)
		}
		if !strings.Contains(response.Body.String(), "allowed types are") ||
			!strings.Contains(response.Body.String(), attachmentspkg.MIMETextPlain) {
			t.Fatalf("unsupported MIME body = %q, want the configured allowed types", response.Body.String())
		}
	})

	t.Run("Should refuse a phone upload that is not an image before storage", func(t *testing.T) {
		t.Parallel()
		stored := false
		fixture := newSessionAttachmentFixture(
			t, func(ctx context.Context, _ string, write func(context.Context) error) error {
				stored = true
				return write(ctx)
			},
		)
		phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		request := newMultipartAttachmentRequest(
			t,
			http.MethodPost,
			"/api/workspaces/workspace/sessions/sess-1/attachments",
			"photo.jpg",
			[]byte("plain text"),
		).WithContext(phone)
		response := serveSessionAttachmentRequest(t, fixture.Engine, request)
		if response.Code != http.StatusForbidden ||
			!strings.Contains(response.Body.String(), "attachment_type_not_allowed_for_device_kind") {
			t.Fatalf("phone upload = %d %s, want 403", response.Code, response.Body.String())
		}
		if stored {
			t.Fatal("phone upload reached attachment storage")
		}
	})

	t.Run("Should reject multipart requests with an extra field", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)

		response := serveSessionAttachmentRequest(t, fixture.Engine, newMultipartAttachmentRequestWithExtraField(
			t,
			"/api/workspaces/workspace/sessions/sess-1/attachments",
		))
		if response.Code != http.StatusBadRequest {
			t.Fatalf(
				"extra field status = %d, want %d; body=%s",
				response.Code,
				http.StatusBadRequest,
				response.Body.String(),
			)
		}
		if !strings.Contains(response.Body.String(), "exactly one attachment file field") {
			t.Fatalf("extra field body = %q, want single-file error", response.Body.String())
		}
	})

	t.Run("Should reject a foreign workspace before touching storage", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)
		data := []byte("must stay private")
		response := serveSessionAttachmentRequest(t, fixture.Engine, newMultipartAttachmentRequest(
			t,
			http.MethodPost,
			"/api/workspaces/other-workspace/sessions/sess-1/attachments",
			"private.txt",
			data,
		))
		if response.Code != http.StatusNotFound {
			t.Fatalf(
				"foreign workspace status = %d, want %d; body=%s",
				response.Code,
				http.StatusNotFound,
				response.Body.String(),
			)
		}

		digest := sha256.Sum256(data)
		id := "att_" + hex.EncodeToString(digest[:])
		if ref, err := fixture.Store.Stat(t.Context(), "stable-workspace", "sess-1", id); err == nil {
			t.Fatalf("foreign upload stable scope returned ref %#v", ref)
		} else if !errors.Is(err, attachmentspkg.ErrNotFound) {
			t.Fatalf("foreign upload stable scope stat error = %v, want %v", err, attachmentspkg.ErrNotFound)
		}
		if ref, err := fixture.Store.Stat(t.Context(), "stable-other-workspace", "sess-1", id); err == nil {
			t.Fatalf("foreign upload other scope returned ref %#v", ref)
		} else if !errors.Is(err, attachmentspkg.ErrNotFound) {
			t.Fatalf("foreign upload other scope stat error = %v, want %v", err, attachmentspkg.ErrNotFound)
		}
	})

	// Invariant: inherited attachment bytes survive a delete through the predecessor ID.
	// Owner: attachment HTTP mutation with the daemon Manager. Suite: TestSessionAttachmentHandlers.
	t.Run("Should keep attachments read-only in replaced history", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newReplacedRouteManager(t, "registry-workspace", "sess-1")
		fixture := newSessionAttachmentFixture(t, manager.MutateSessionAttachment)
		path := "/api/workspaces/workspace/sessions/sess-1/attachments"
		data := []byte("inherited attachment")
		ref, err := fixture.Store.Put(t.Context(), attachmentspkg.PutRequest{
			WorkspaceID: "registry-workspace", SessionID: "sess-1", Name: "inherited.txt", Data: data,
		})
		if err != nil {
			t.Fatal(err)
		}
		upload := serveSessionAttachmentRequest(t, fixture.Engine,
			newMultipartAttachmentRequest(t, http.MethodPost, path, "new.txt", []byte("new file")))
		assertReplacedRouteResponse(t, upload)
		path += "/" + ref.ID
		response := serveSessionAttachmentRequest(t, fixture.Engine,
			httptest.NewRequestWithContext(t.Context(), http.MethodDelete, path, http.NoBody))
		assertReplacedRouteResponse(t, response)
		read := serveSessionAttachmentRequest(t, fixture.Engine,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, path+"/bytes", http.NoBody))
		if read.Code != http.StatusOK || !bytes.Equal(read.Body.Bytes(), data) {
			t.Fatalf("inherited bytes = %d %q, want %q", read.Code, read.Body.Bytes(), data)
		}
	})

	t.Run("Should delete an attachment and hide it afterward", func(t *testing.T) {
		t.Parallel()
		fixture := newSessionAttachmentFixture(t)
		path := "/api/workspaces/workspace/sessions/sess-1/attachments"
		upload := serveSessionAttachmentRequest(
			t,
			fixture.Engine,
			newMultipartAttachmentRequest(t, http.MethodPost, path, "delete.txt", []byte("delete me")),
		)
		if upload.Code != http.StatusCreated {
			t.Fatalf("upload status = %d, want %d; body=%s", upload.Code, http.StatusCreated, upload.Body.String())
		}
		var payload contract.SessionAttachmentUploadResponse
		testutil.DecodeJSONResponse(t, upload, &payload)

		deleteResponse := serveSessionAttachmentRequest(t, fixture.Engine, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			path+"/"+payload.Attachment.ID,
			http.NoBody,
		))
		if deleteResponse.Code != http.StatusNoContent || deleteResponse.Body.Len() != 0 {
			t.Fatalf(
				"delete response = status %d body %q, want 204 with empty body",
				deleteResponse.Code,
				deleteResponse.Body.String(),
			)
		}

		readResponse := serveSessionAttachmentRequest(t, fixture.Engine, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			path+"/"+payload.Attachment.ID+"/bytes",
			http.NoBody,
		))
		if readResponse.Code != http.StatusNotFound {
			t.Fatalf(
				"read after delete status = %d, want %d; body=%s",
				readResponse.Code,
				http.StatusNotFound,
				readResponse.Body.String(),
			)
		}
		var refusal contract.ErrorPayload
		testutil.DecodeJSONResponse(t, readResponse, &refusal)
		if refusal.Code != "attachment_not_found" {
			t.Fatalf("read after delete code = %q, want attachment_not_found", refusal.Code)
		}
	})
}

func TestSessionAttachmentRequestBodyLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		maxFileBytes int64
		want         int64
	}{
		{
			name:         "Should disable the body limit when the file ceiling is non-positive",
			maxFileBytes: 0,
			want:         0,
		},
		{
			name:         "Should disable the body limit when the file ceiling is negative",
			maxFileBytes: -1,
			want:         0,
		},
		{
			name:         "Should saturate the body limit before it overflows",
			maxFileBytes: math.MaxInt64,
			want:         math.MaxInt64,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := core.SessionAttachmentRequestBodyLimit(tt.maxFileBytes); got != tt.want {
				t.Fatalf("SessionAttachmentRequestBodyLimit(%d) = %d, want %d", tt.maxFileBytes, got, tt.want)
			}
		})
	}
}

type sessionAttachmentManager struct {
	*testutil.StubSessionManager
	guard func(context.Context, string, func(context.Context) error) error
}

func (m sessionAttachmentManager) MutateSessionAttachment(
	ctx context.Context, id string, mutate func(context.Context) error,
) error {
	if m.guard != nil {
		return m.guard(ctx, id, mutate)
	}
	return mutate(ctx)
}

func newSessionAttachmentFixture(
	t *testing.T, guards ...func(context.Context, string, func(context.Context) error) error,
) sessionAttachmentFixture {
	t.Helper()
	const maxFileBytes int64 = 64
	homePaths := testutil.NewTestHomePaths(t)
	cfg := testutil.ConfigForTest(homePaths)
	cfg.Session.Attachments.MaxFileBytes = maxFileBytes
	store, err := attachmentspkg.OpenFilesystemAttachmentStore(
		t.Context(),
		attachmentspkg.FilesystemStoreConfig{
			Root:      filepath.Join(t.TempDir(), "session-attachments"),
			Retention: attachmentspkg.AttachmentRetention{MaxCount: 16, MaxBytes: 1 << 20, MaxAge: time.Hour},
			Limits: attachmentspkg.StoreLimits{
				MaxFileBytes: maxFileBytes,
				AllowedMIME:  cfg.Session.Attachments.AllowedMIME,
			},
		},
	)
	if err != nil {
		t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
	}
	manager := &testutil.StubSessionManager{StatusFn: func(ctx context.Context, id string) (*session.Info, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if id != "sess-1" {
			return nil, session.ErrSessionNotFound
		}
		info := testutil.NewSessionInfo(id)
		info.WorkspaceID = "registry-workspace"
		return info, nil
	}}
	workspaces := testutil.StubWorkspaceService{
		ResolveFn: func(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
			if err := ctx.Err(); err != nil {
				return workspacepkg.ResolvedWorkspace{}, err
			}
			switch strings.TrimSpace(ref) {
			case "workspace":
				return workspacepkg.ResolvedWorkspace{
					ID: "registry-workspace", Name: "workspace",
					WorkspaceID: "stable-workspace",
				}, nil
			case "other-workspace":
				return workspacepkg.ResolvedWorkspace{
					ID: "registry-other-workspace", Name: "other-workspace",
					WorkspaceID: "stable-other-workspace",
				}, nil
			default:
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
			}
		},
	}
	attachmentManager := sessionAttachmentManager{StubSessionManager: manager}
	if len(guards) > 0 {
		attachmentManager.guard = guards[0]
	}
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		Sessions:           attachmentManager,
		Workspaces:         workspaces,
		SessionAttachments: store,
		Config:             cfg,
		MaskInternalErrors: false,
	})
	engine := gin.New()
	workspaceSessions := engine.Group("/api/workspaces/:workspace_id/sessions/:session_id")
	workspaceSessions.POST("/attachments", handlers.UploadSessionAttachment)
	workspaceSessions.GET("/attachments/:attachment_id/bytes", handlers.ReadSessionAttachmentBytes)
	workspaceSessions.DELETE("/attachments/:attachment_id", handlers.DeleteSessionAttachment)
	return sessionAttachmentFixture{Engine: engine, Store: store, MaxFileBytes: maxFileBytes}
}

func newMultipartAttachmentRequest(
	t *testing.T,
	method string,
	path string,
	filename string,
	data []byte,
) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if bytesWritten, err := part.Write(data); err != nil {
		t.Fatalf("multipart file write error = %v", err)
	} else if bytesWritten != len(data) {
		t.Fatalf("multipart file bytes written = %d, want %d", bytesWritten, len(data))
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("multipart writer close error = %v", err)
	}
	request := httptest.NewRequestWithContext(t.Context(), method, path, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func newMultipartAttachmentRequestWithExtraField(t *testing.T, path string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "notes.txt")
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := part.Write([]byte("hello")); err != nil {
		t.Fatalf("multipart file write error = %v", err)
	}
	if err := writer.WriteField("caption", "not allowed"); err != nil {
		t.Fatalf("multipart extra field write error = %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("multipart writer close error = %v", err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func serveSessionAttachmentRequest(
	t *testing.T,
	engine http.Handler,
	request *http.Request,
) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}
