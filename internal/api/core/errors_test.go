package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/ginutil"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/diagnostics"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

func TestProjectHookPublicationApplyError(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve hook publication status on a masked apply failure", func(t *testing.T) {
		t.Parallel()
		const privateCause = "apply history database unavailable"
		err := errors.Join(errors.New(privateCause), settingspkg.ErrProjectHookPublication)
		status := StatusForSettingsError(err)
		payload := ErrorPayloadForStatus(status, err, true)
		if status != http.StatusInternalServerError || payload.Code != settingspkg.ProjectHookPublicationFailedCode ||
			payload.Details["hook_publication"] != settingspkg.ProjectHookPublicationFailedCode ||
			!strings.Contains(payload.Error, settingspkg.ProjectHookPublicationMessage) ||
			strings.Contains(payload.Error, privateCause) {
			t.Fatalf("apply error response = %d %+v", status, payload)
		}
	})
}

func TestRespondErrorCancellation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		err           error
		canceled      bool
		requestStatus int
		status        int
	}{
		{"Should classify wrapped cancellation", fmt.Errorf("read: %w", context.Canceled), false, 500, 499},
		{"Should classify canceled read commits", sql.ErrTxDone, true, 500, 499},
		{"Should preserve live double commit errors", sql.ErrTxDone, false, 500, 500},
		{"Should answer an expired deadline with a gateway timeout", context.DeadlineExceeded, false, 500, 504},
		{"Should report an expired dependency deadline", context.DeadlineExceeded, false, 503, 504},
		{"Should preserve database lock failures", errors.New("database is locked"), false, 500, 500},
		{"Should retain server failures after the client disconnects", errors.New("database is locked"), true, 500, 499},
		{"Should avoid server warnings for disconnected client errors", errors.New("unknown session"), true, 404, 499},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			var logs strings.Builder
			h := &BaseHandlers{Logger: slog.New(slog.NewTextHandler(&logs, nil)), MaskInternalErrors: true}
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/sessions", http.NoBody)
			h.respondError(c, tc.requestStatus, tc.err)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d", response.Code, tc.status)
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if tc.status == 499 {
				if payload.Error != context.Canceled.Error() || strings.Contains(logs.String(), "level=ERROR") {
					t.Fatalf("cancellation = %s, logs = %s", response.Body.String(), logs.String())
				}
				if errors.Is(tc.err, context.Canceled) || tc.requestStatus < 500 {
					if logs.Len() != 0 {
						t.Fatalf("ordinary cancellation logged a server cause: %s", logs.String())
					}
				} else if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), tc.err.Error()) || !strings.Contains(logs.String(), "original_status=500") {
					t.Fatalf("disconnected server failure lost its cause: %s", logs.String())
				}
				return
			}
			want := http.StatusText(http.StatusInternalServerError)
			if tc.status == http.StatusGatewayTimeout {
				want = "The request took too long. Try again."
			}
			if payload.Error != want || !strings.Contains(logs.String(), tc.err.Error()) {
				t.Fatalf("failure = %s, logs = %s", response.Body.String(), logs.String())
			}
		})
	}
}

// Invariant: a writer with its own error payload follows the rules of RespondError. The request line keeps the cause
// of a server error, and a request that its client left is no failure.
func TestDomainErrorWriters(t *testing.T) {
	t.Parallel()
	handlers := &BaseHandlers{MaskInternalErrors: true}
	for name, respond := range map[string]func(*gin.Context, error){
		"label": func(c *gin.Context, err error) {
			respondLabelError(c, errors.Join(store.LabelFailure("unavailable", nil), err))
		},
		"browser":        browserError,
		"panel":          func(c *gin.Context, err error) { respondSessionPanel(c, http.StatusOK, nil, err) },
		"tool":           handlers.respondToolError,
		"terminal":       handlers.respondTerminalError,
		"app token":      func(c *gin.Context, err error) { RespondAppTokenError(c, err, false) },
		"ingress":        handlers.respondIngressError,
		"profile":        respondProfileError,
		"window manager": func(c *gin.Context, err error) { handlers.respondWindowManagerError(c, "ws-1", err) },
		"cmd palette":    func(c *gin.Context, err error) { handlers.respondCmdPaletteError(c, "ws-1", err) },
		"computer": func(c *gin.Context, err error) {
			handlers.computerResult(c, 0, nil, fmt.Errorf("%w: %w", computers.ErrRequestFailed, err))
		},
	} {
		for _, tc := range []struct {
			name     string
			err      error
			canceled bool
			level    string
			cause    string
		}{
			{
				name: "Should keep the cause of a live failure", err: errors.New("database is locked"),
				level: "level=ERROR", cause: "database is locked",
			},
			{
				name: "Should keep the cause after the client left", err: errors.New("database is locked"),
				canceled: true, level: "level=WARN", cause: "database is locked",
			},
			{
				name: "Should not report a canceled read", err: fmt.Errorf("read: %w", context.Canceled),
				canceled: true, level: "level=DEBUG",
			},
		} {
			t.Run(tc.name+" in the "+name+" writer", func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.canceled {
					cancel()
				}
				var logs strings.Builder
				requestLog := ginutil.RequestLog{
					Logger:  slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
					Message: "test: request",
					Surface: ginutil.SurfaceHTTP,
				}
				engine := gin.New()
				engine.Use(requestLog.Middleware())
				engine.GET("/api/fixture", func(c *gin.Context) { respond(c, tc.err) })
				response := httptest.NewRecorder()
				engine.ServeHTTP(
					response, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/fixture", http.NoBody),
				)
				if tc.canceled != (response.Code == statusClientClosedRequest) ||
					response.Code < http.StatusBadRequest {
					t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
				}
				line := logs.String()
				if !strings.Contains(line, tc.level) || !strings.Contains(line, tc.cause) ||
					strings.Contains(line, "error=") != (tc.cause != "") {
					t.Fatalf("request line = %s, want %s with cause %q", line, tc.level, tc.cause)
				}
			})
		}
	}
}

func TestActorErrorHelpers(t *testing.T) {
	t.Parallel()

	wrapped := NewActorValidationError(errors.New("bad input"))
	if !errors.Is(wrapped, actorpkg.ErrValidation) {
		t.Fatalf("NewActorValidationError() = %v, want wrapped actor validation sentinel", wrapped)
	}
	if got := NewActorValidationError(nil); got != nil {
		t.Fatalf("NewActorValidationError(nil) = %v, want nil", got)
	}

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil", err: nil, want: http.StatusOK},
		{
			name: "Should map boot admission to a retryable service status",
			err:  admission.ErrStarting,
			want: http.StatusServiceUnavailable,
		},
		{name: "validation", err: actorpkg.ErrValidation, want: http.StatusBadRequest},
		{name: "permission denied", err: actorpkg.ErrPermissionDenied, want: http.StatusForbidden},
		{name: "session missing", err: session.ErrSessionNotFound, want: http.StatusNotFound},
		{name: "os not exist", err: os.ErrNotExist, want: http.StatusNotFound},
		{name: "workspace root missing", err: workspacepkg.ErrWorkspaceRootMissing, want: http.StatusGone},
		{
			name: "workspace resolver unavailable",
			err:  workspacepkg.ErrWorkspaceResolverUnavailable,
			want: http.StatusServiceUnavailable,
		},
		{name: "attach locked", err: store.ErrSessionAttachLocked, want: http.StatusConflict},
		{name: "default", err: errors.New("boom"), want: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := StatusForActorError(tt.err); got != tt.want {
				t.Fatalf("StatusForActorError(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestLoopErrorHelpers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "Should map nil Loop errors to OK", err: nil, want: http.StatusOK},
		{
			name: "Should map duplicate Loop definitions to conflict",
			err:  looppkg.ErrDefinitionExists,
			want: http.StatusConflict,
		},
		{
			name: "Should map missing Loop definitions to not found",
			err:  looppkg.ErrDefinitionNotFound,
			want: http.StatusNotFound,
		},
		{
			name: "Should map Loop validation errors to bad request",
			err:  looppkg.ErrValidation,
			want: http.StatusBadRequest,
		},
		{
			name: "Should map read-only Loop definitions to forbidden",
			err:  looppkg.ErrDefinitionReadOnly,
			want: http.StatusForbidden,
		},
		{
			name: "Should map invalid Loop transitions to unprocessable entity",
			err:  looppkg.ErrInvalidTransition,
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "Should map Loop transition conflicts to conflict",
			err:  looppkg.ErrTransitionConflict,
			want: http.StatusConflict,
		},
		{
			name: "Should map Loop catalog cursor errors to bad request",
			err:  looppkg.ErrCatalogCursorInvalid,
			want: http.StatusBadRequest,
		},
		{
			name: "Should map missing Loop catalog workspaces to not found",
			err:  workspacepkg.ErrWorkspaceNotFound,
			want: http.StatusNotFound,
		},
		{
			name: "Should map missing Loop catalog roots to gone",
			err:  workspacepkg.ErrWorkspaceRootMissing,
			want: http.StatusGone,
		},
		{
			name: "Should map unavailable Loop catalogs to service unavailable",
			err:  looppkg.ErrCatalogUnavailable,
			want: http.StatusServiceUnavailable,
		},
		{
			name: "Should preserve missing actor identity as unauthorized",
			err:  agentidentity.ErrIdentityRequired,
			want: http.StatusUnauthorized,
		},
		{
			name: "Should preserve unavailable actor lookup as service unavailable",
			err:  agentidentity.ErrIdentityLookupUnavailable,
			want: http.StatusServiceUnavailable,
		},
		{
			name: "Should map a runtime validation caused by a disabled provider to conflict",
			err: looppkg.NewRuntimeValidationCauseError(
				&compozyconfig.ProviderDisabledError{Provider: "gemini"},
				looppkg.RuntimeValidationItem{Field: "provider", Value: "gemini", Reason: "provider_disabled"},
			),
			want: http.StatusConflict,
		},
		{
			name: "Should map unknown Loop errors to internal server error",
			err:  errors.New("boom"),
			want: http.StatusInternalServerError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := StatusForLoopError(tt.err); got != tt.want {
				t.Fatalf("StatusForLoopError(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestRespondErrorFallbackBranches(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		status         int
		err            error
		mask           bool
		wantErr        string
		wantCode       string
		wantStatus     int
		wantRetryAfter string
	}{
		{name: "unknown error fallback", status: 0, err: nil, mask: false, wantErr: "unknown error", wantStatus: 200},
		{
			name:       "masked internal fallback",
			status:     599,
			err:        nil,
			mask:       true,
			wantErr:    "internal server error",
			wantStatus: 599,
		},
		{
			name:       "known draining error remains actionable",
			status:     http.StatusServiceUnavailable,
			err:        admission.ErrDraining,
			mask:       true,
			wantErr:    admission.ErrDraining.Error(),
			wantStatus: http.StatusServiceUnavailable,

			wantRetryAfter: "2",
		},
		{
			name:       "Should tell the client when to retry a daemon that starts",
			status:     http.StatusInternalServerError,
			err:        fmt.Errorf("create session: %w", admission.ErrStarting),
			mask:       true,
			wantErr:    admission.ErrStarting.Error(),
			wantCode:   admission.StartingCode,
			wantStatus: http.StatusServiceUnavailable,

			wantRetryAfter: "2",
		},
		{
			name:       "Should not promise a retry time for another unavailable service",
			status:     http.StatusServiceUnavailable,
			err:        errors.New("scanner is off"),
			wantErr:    "scanner is off",
			wantStatus: http.StatusServiceUnavailable,
		},
		{
			name:       "Should report a missing project folder that no domain mapped",
			status:     http.StatusInternalServerError,
			err:        fmt.Errorf("accept: %w", workspacepkg.ErrWorkspaceRootMissing),
			mask:       true,
			wantErr:    "accept: " + workspacepkg.ErrWorkspaceRootMissing.Error(),
			wantCode:   "workspace_root_missing",
			wantStatus: http.StatusGone,
		},
		{
			name:       "Should report a missing project folder that a dependency reported",
			status:     http.StatusServiceUnavailable,
			err:        fmt.Errorf("accept: %w", workspacepkg.ErrWorkspaceRootMissing),
			mask:       true,
			wantErr:    "accept: " + workspacepkg.ErrWorkspaceRootMissing.Error(),
			wantCode:   "workspace_root_missing",
			wantStatus: http.StatusGone,
		},
		{
			name:       "Should hide the cause of an expired deadline on a masked transport",
			status:     http.StatusInternalServerError,
			err:        fmt.Errorf("read private index: %w", context.DeadlineExceeded),
			mask:       true,
			wantErr:    "The request took too long. Try again.",
			wantCode:   "request_timed_out",
			wantStatus: http.StatusGatewayTimeout,
		},
		{
			name:       "Should name the cause of an expired deadline on an operator transport",
			status:     http.StatusInternalServerError,
			err:        fmt.Errorf("read index: %w", context.DeadlineExceeded),
			wantErr:    "The request took too long. Try again. (read index: context deadline exceeded)",
			wantCode:   "request_timed_out",
			wantStatus: http.StatusGatewayTimeout,
		},
		{
			name:       "Should keep the status that a domain chose for its own deadline",
			status:     http.StatusBadGateway,
			err:        fmt.Errorf("draft: %w", context.DeadlineExceeded),
			wantErr:    "draft: context deadline exceeded",
			wantStatus: http.StatusBadGateway,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			RespondError(ctx, tt.status, tt.err, tt.mask)

			var payload contract.ErrorPayload
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal() error = %v", err)
			}
			if payload.Error != tt.wantErr {
				t.Fatalf("payload.Error = %q, want %q", payload.Error, tt.wantErr)
			}
			if recorder.Code != tt.wantStatus || payload.Code != tt.wantCode {
				t.Fatalf("status = %d, code = %q, want %d and %q",
					recorder.Code, payload.Code, tt.wantStatus, tt.wantCode)
			}
			if got := recorder.Header().Get("Retry-After"); got != tt.wantRetryAfter {
				t.Fatalf("Retry-After = %q, want %q", got, tt.wantRetryAfter)
			}
		})
	}
}

func TestRespondErrorDiagnosticPayload(t *testing.T) {
	t.Run("Should include redacted diagnostic when error carries one", func(t *testing.T) {
		// not parallel: gin.SetMode mutates process-global state.
		gin.SetMode(gin.TestMode)
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		item := diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "api.config_invalid",
			Code:          contract.CodeConfigInvalid,
			Category:      contract.CategoryConfig,
			Title:         "Config invalid",
			Message:       "config token=api-secret failed",
			Severity:      contract.SeverityCritical,
			DataFreshness: contract.FreshnessLive,
		},
			diagnostics.WithEvidence(map[string]any{"api_key": "sk-secret"}),
		)
		RespondError(
			ctx,
			http.StatusUnprocessableEntity,
			diagnostics.NewStructuredError(item, errors.New("token=cause-secret")),
			false,
		)
		if recorder.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnprocessableEntity)
		}

		var payload contract.ErrorPayload
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if payload.Diagnostic == nil {
			t.Fatal("payload.Diagnostic = nil, want diagnostic")
		}
		if payload.Diagnostic.Code != contract.CodeConfigInvalid {
			t.Fatalf("payload.Diagnostic.Code = %q, want %q", payload.Diagnostic.Code, contract.CodeConfigInvalid)
		}
		if payload.Diagnostic.Evidence["api_key"] != "[REDACTED]" {
			t.Fatalf(
				"payload.Diagnostic.Evidence[api_key] = %#v, want redacted",
				payload.Diagnostic.Evidence["api_key"],
			)
		}
		for _, leaked := range []string{"api-secret", "sk-secret", "cause-secret"} {
			if body := recorder.Body.String(); strings.Contains(body, leaked) {
				t.Fatalf("response body = %s leaked %q", body, leaked)
			}
		}
	})
	t.Run("Should keep the diagnostic code of a derive failure after an expired deadline", func(t *testing.T) {
		t.Parallel()
		item := diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "daemon.unavailable",
			Code:          contract.CodeDaemonUnavailable,
			Category:      contract.CategoryDaemon,
			Title:         "Daemon unavailable",
			Message:       "The start took too long.",
			Severity:      contract.SeverityError,
			DataFreshness: contract.FreshnessLive,
		})
		for _, tc := range []struct {
			err      error
			wantCode string
		}{
			{diagnostics.NewStructuredError(item, context.DeadlineExceeded), contract.CodeDaemonUnavailable},
			{fmt.Errorf("start: %w", context.DeadlineExceeded), "request_timed_out"},
		} {
			payload := deriveErrorPayload(ErrorPayloadForStatus(http.StatusInternalServerError, tc.err, true), tc.err)
			if payload.Code != tc.wantCode {
				t.Fatalf("derive payload code = %q, want %q", payload.Code, tc.wantCode)
			}
		}
	})
	t.Run("Should return redacted retry guidance after a failed session reload and replay", func(t *testing.T) {
		t.Parallel()
		const secret = "sk-live-0123456789abcdefghijklmnopqrstuv"
		refusal := &session.RebindTimeoutError{
			LoadTimeout: fmt.Errorf("session/load: %w", context.DeadlineExceeded),
			Fallback:    fmt.Errorf("hosted proxy bind failed: Authorization: Bearer %s", secret),
		}
		err := fmt.Errorf("prompt runtime rebind: %w", refusal)
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		RespondError(ctx, http.StatusInternalServerError, err, true)

		var payload contract.ErrorPayload
		if decodeErr := json.Unmarshal(recorder.Body.Bytes(), &payload); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if recorder.Code != http.StatusGatewayTimeout || StatusForSessionError(err) != http.StatusGatewayTimeout {
			t.Fatalf("HTTP status = %d, mapped status = %d; want 504; payload = %+v",
				recorder.Code, StatusForSessionError(err), payload)
		}
		if payload.Code != session.SessionRebindTimeoutCode || !payload.Retryable ||
			!strings.Contains(payload.Error, "Retry") ||
			!strings.Contains(payload.Error, "Continue/Fork") ||
			!strings.HasSuffix(payload.Error, "("+session.SessionRebindTimeoutCode+")") {
			t.Fatalf("rebind timeout payload = %+v, want actionable retryable guidance and code", payload)
		}
		if payload.ProviderError == "" || !strings.Contains(payload.ProviderError, "hosted proxy bind failed") ||
			strings.Contains(payload.ProviderError, secret) || len(payload.ProviderError) > 2048 {
			t.Fatalf("provider_error = %q, want redacted, bounded load/replay diagnostics", payload.ProviderError)
		}
	})
}

func TestRespondOpenAIErrorRedaction(t *testing.T) {
	t.Run("Should redact secret-shaped OpenAI error messages", func(t *testing.T) {
		// not parallel: gin.SetMode mutates process-global state.
		gin.SetMode(gin.TestMode)
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)

		RespondOpenAIError(
			ctx,
			http.StatusBadRequest,
			errors.New("provider returned Authorization: Bearer sk-openai-secret"),
			false,
		)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
		}

		var payload contract.OpenAIErrorResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if strings.Contains(payload.Error.Message, "sk-openai-secret") {
			t.Fatalf("payload.Error.Message = %q leaked secret", payload.Error.Message)
		}
		if !strings.Contains(payload.Error.Message, "[REDACTED]") {
			t.Fatalf("payload.Error.Message = %q, want redacted marker", payload.Error.Message)
		}
	})
	t.Run("Should answer an expired deadline like the other routes", func(t *testing.T) {
		t.Parallel()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)

		RespondOpenAIError(
			ctx, http.StatusInternalServerError, fmt.Errorf("read models: %w", context.DeadlineExceeded), true,
		)

		var payload contract.OpenAIErrorResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if recorder.Code != http.StatusGatewayTimeout || payload.Error.Type != "server_error" ||
			payload.Error.Message != "The request took too long. Try again." {
			t.Fatalf("status = %d, payload = %#v", recorder.Code, payload.Error)
		}
	})
}

func TestErrorPayloadForError(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a queue confirmation escape error without exposing the escape", func(t *testing.T) {
		t.Parallel()
		_, err := expectedQueuedIDs("expected_queued_ids=%ZZ")
		if cause, ok := errors.AsType[url.EscapeError](err); !ok || cause != "%ZZ" {
			t.Fatalf("expectedQueuedIDs() error = %v, want original URL escape error", err)
		}
		if got := ErrorPayloadForError(err).Error; got != "invalid queue clear query" {
			t.Fatalf("public queue query error = %q", got)
		}
	})
	t.Run("Should preserve a queue confirmation JSON error without exposing the token", func(t *testing.T) {
		t.Parallel()
		_, err := expectedQueuedIDs("expected_queued_ids=[!]")
		if cause, ok := errors.AsType[*json.SyntaxError](err); !ok || cause.Offset != 2 {
			t.Fatalf("expectedQueuedIDs() error = %v, want JSON syntax error at offset 2", err)
		}
		const want = "expected_queued_ids must be a JSON array of queue entry IDs"
		if got := ErrorPayloadForError(err).Error; got != want {
			t.Fatalf("public queue confirmation error = %q", got)
		}
	})
	t.Run("Should expose queue capacity and preserve the edited draft on dispatch refusal", func(t *testing.T) {
		t.Parallel()
		full := &store.SessionInputQueueFullError{SessionID: "sess-1", Cap: 3, Count: 3}
		payload := ErrorPayloadForError(full)
		if StatusForSessionError(full) != http.StatusConflict || payload.Code != "queue_full" ||
			payload.Diagnostic == nil {
			t.Fatalf("queue full payload = %#v", payload)
		}
		if payload.Diagnostic.Evidence["queue_cap"] != 3 || payload.Diagnostic.Evidence["queue_count"] != 3 {
			t.Fatalf("queue capacity evidence = %#v", payload.Diagnostic.Evidence)
		}
		// Once dispatch begins, both in-flight and completed sends preserve the refused edit.
		for _, status := range []string{store.SessionInputQueueStatusDispatching, store.SessionInputQueueStatusSent} {
			entry := &store.SessionInputNotQueuedError{EntryID: "entry-1", Status: status, Text: "edited draft"}
			payload = ErrorPayloadForError(entry)
			if StatusForSessionError(entry) != http.StatusConflict || payload.Code != "entry_dispatching" ||
				payload.Details["text"] != "edited draft" || payload.Details["entry_id"] != "entry-1" {
				t.Fatalf("dispatch refusal for %s = %#v", status, payload)
			}
		}
	})
	t.Run("Should distinguish a removed queue entry from a dispatch without returning draft text", func(t *testing.T) {
		t.Parallel()
		for _, status := range []string{store.SessionInputQueueStatusCanceled, store.SessionInputQueueStatusFailed} {
			entry := &store.SessionInputNotQueuedError{EntryID: "entry-1", Status: status, Text: "changed annotation"}
			err := fmt.Errorf("replace input: %w", entry)
			payload := ErrorPayloadForError(err)
			if StatusForSessionError(err) != http.StatusConflict || payload.Code != "entry_terminal" ||
				payload.Retryable || payload.Details["text"] != "" || strings.Contains(payload.Error, entry.Text) {
				t.Fatalf("terminal refusal for %s = %#v", status, payload)
			}
		}
		missing := store.ErrSessionInputQueueEntryNotFound
		if StatusForSessionError(missing) != http.StatusNotFound ||
			ErrorPayloadForError(missing).Code == "entry_terminal" {
			t.Fatal("missing or hidden input reported as a terminal row")
		}
	})
	t.Run("Should expose actionable session refusals with their HTTP status", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err    error
			code   string
			status int
		}{
			{workspacepkg.ErrWorkspaceRootMissing, "workspace_root_missing", http.StatusGone},
			{session.ErrSessionNotFound, "session_not_found", http.StatusNotFound},
			{store.ErrSessionNotFound, "session_not_found", http.StatusNotFound},
			{&session.ErrSessionMoved{MoveID: "mv_fixture", Computer: "devbox"}, "session_moved", http.StatusConflict},
			{session.ErrSessionMoveInProgress, "session_move_in_progress", http.StatusConflict},
			{store.ErrSessionInputQueueFull, "queue_full", http.StatusConflict},
			{store.ErrSessionInputQueueChanged, "queue_changed", http.StatusConflict},
			{store.ErrSessionInputAgentAuthored, "input_agent_authored", http.StatusConflict},
			{
				errors.Join(store.ErrSessionInputQueueChanged, store.ErrSessionInputMutationConflict),
				"send_conflict", http.StatusConflict,
			},
			{
				errors.Join(session.ErrSessionMessageHopLimit, store.ErrSessionInputQueueChanged),
				"queue_changed", http.StatusConflict,
			},
			{store.ErrSessionInputProtected, "input_protected", http.StatusConflict},
			{store.ErrSessionInputHeld, "input_held", http.StatusConflict},
			{store.ErrSessionInputMutationConflict, "send_conflict", http.StatusConflict},
			{&compozyconfig.ProviderDisabledError{Provider: "gemini"}, "provider_disabled", http.StatusConflict},
		} {
			err := fmt.Errorf("send refused: %w", tc.err)
			payload := ErrorPayloadForError(err)
			if payload.Code != tc.code || StatusForSessionError(err) != tc.status {
				t.Fatalf(
					"refusal %v = %#v, status=%d; want %s/%d",
					tc.err,
					payload,
					StatusForSessionError(err),
					tc.code,
					tc.status,
				)
			}
		}
	})

	t.Run("Should title provider enabled diagnostics after the provider, not a role", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err   error
			title string
		}{
			{&compozyconfig.ProviderDisabledError{Provider: "gemini"}, "Provider is disabled"},
			{&compozyconfig.ProviderDefaultDisableError{Provider: "codex"}, "Default provider can't be disabled"},
		} {
			payload := ErrorPayloadForError(fmt.Errorf("start refused: %w", tc.err))
			if payload.Diagnostic == nil || payload.Diagnostic.Title != tc.title {
				t.Fatalf("diagnostic for %v = %#v, want title %q", tc.err, payload.Diagnostic, tc.title)
			}
		}
	})

	t.Run("Should expose superseded sessions as a structured conflict", func(t *testing.T) {
		t.Parallel()
		err := fmt.Errorf("admission: %w", store.ErrSessionSuperseded)
		payload := ErrorPayloadForError(err)
		if StatusForSessionError(err) != http.StatusConflict || payload.Code != "session_superseded" {
			t.Fatalf("superseded refusal = %#v", payload)
		}
	})

	t.Run("Should expose the observed turn in a stale prompt fence refusal", func(t *testing.T) {
		t.Parallel()
		err := &session.ActiveTurnMismatchError{ExpectedTurnID: "turn-old", CurrentTurnID: "turn-live"}
		payload := ErrorPayloadForError(err)
		if StatusForSessionError(err) != http.StatusConflict || payload.Code != "active_turn_mismatch" ||
			payload.CurrentTurnID != "turn-live" {
			t.Fatalf("stale fence refusal=%#v", payload)
		}
	})

	t.Run("Should preserve the branch holder path in structured worktree refusal details", func(t *testing.T) {
		t.Parallel()

		const holderPath = "/tmp/compozy/worktrees/payments-retry"
		payload := ErrorPayloadForError(&worktree.RefusalError{
			Cause:  worktree.ErrBranchHeld,
			Detail: holderPath,
		})
		if payload.Code != "branch_held_by_worktree" ||
			payload.Details["detail"] != holderPath ||
			payload.Details["worktree_path"] != holderPath {
			t.Fatalf("branch-held refusal payload = %#v, want structured holder path", payload)
		}
	})

	t.Run("Should preserve machine-readable Loop lifecycle reason details", func(t *testing.T) {
		t.Parallel()

		payload := ErrorPayloadForError(&looppkg.ReasonError{
			Code: looppkg.ReasonCodeAlreadyDecided,
			Err:  looppkg.ErrTransitionConflict,
			Meta: map[string]string{
				looppkg.ReasonMetaActualState:        "quarantined",
				looppkg.ReasonMetaAllowedTransitions: "requeue,cancel",
				looppkg.ReasonMetaWinnerActorID:      "operator:alice",
			},
		})
		if payload.Code != string(looppkg.ReasonCodeAlreadyDecided) ||
			payload.Details[looppkg.ReasonMetaActualState] != "quarantined" ||
			payload.Details[looppkg.ReasonMetaAllowedTransitions] != "requeue,cancel" ||
			payload.Details[looppkg.ReasonMetaWinnerActorID] != "operator:alice" {
			t.Fatalf("Loop lifecycle error payload = %#v", payload)
		}
	})

	t.Run("Should redact structured diagnostic secrets in serialized payload", func(t *testing.T) {
		t.Parallel()

		item := diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "stream.daemon_unavailable",
			Code:          contract.CodeDaemonUnavailable,
			Category:      contract.CategoryDaemon,
			Title:         "Daemon unavailable",
			Message:       "socket token=stream-secret failed",
			Severity:      contract.SeverityError,
			DataFreshness: contract.FreshnessOffline,
		})
		payload := ErrorPayloadForError(diagnostics.NewStructuredError(item, errors.New("token=cause-secret")))
		if payload.Diagnostic == nil {
			t.Fatal("payload.Diagnostic = nil, want diagnostic")
		}
		if payload.Diagnostic.Code != contract.CodeDaemonUnavailable {
			t.Fatalf("payload.Diagnostic.Code = %q, want %q", payload.Diagnostic.Code, contract.CodeDaemonUnavailable)
		}
		for _, leaked := range []string{"stream-secret", "cause-secret"} {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			if strings.Contains(string(raw), leaked) {
				t.Fatalf("payload = %s leaked %q", raw, leaked)
			}
		}
	})
}

// Invariant: reload startup failure refuses admission with retry identity on HTTP and native surfaces.
// Owner: core error mapping; canonical suite: core errors (UT-024b).
func TestMCPReloadAdmissionErrorContract(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		cause  error
		status int
	}{
		{"Should return a retryable conflict for hosted MCP bind timeout", &session.MCPReloadError{
			Provider: "claude", ClientMessageID: "hosted-message",
			Cause: &session.HostedMCPReadinessError{Cause: errors.New("hosted MCP bind timed out")},
		}, http.StatusConflict},
		{"Should return a retryable conflict for hosted MCP projection failure", &session.MCPReloadError{
			Provider: "claude", ClientMessageID: "hosted-message",
			Cause: &session.HostedMCPReadinessError{Cause: errors.New("hosted tool projection failed")},
		}, http.StatusConflict},
		{"Should keep unrelated prompt runtime failures internal", errors.New("persist runtime state"),
			http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := fmt.Errorf("prepare prompt runtime: %w", tc.cause)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			RespondError(ctx, StatusForSessionError(err), err, true)
			var payload contract.ErrorPayload
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != tc.status {
				t.Fatalf("HTTP status = %d, want %d; payload = %+v", recorder.Code, tc.status, payload)
			}
			if refusal, ok := errors.AsType[*session.MCPReloadError](tc.cause); ok {
				if payload.Code != session.MCPReloadFailedCode || !payload.Retryable ||
					payload.ClientMessageID != refusal.ClientMessageID || payload.ProviderError != refusal.Cause.Error() ||
					payload.Error != refusal.Error() {
					t.Fatalf("hosted MCP refusal payload = %+v", payload)
				}
			} else if payload.Retryable || payload.ClientMessageID != "" ||
				payload.Error != http.StatusText(http.StatusInternalServerError) {
				t.Fatalf("internal error payload = %+v", payload)
			}
		})
	}
	t.Run("Should name the provider and the next action when the provider does not start", func(t *testing.T) {
		t.Parallel()
		const secret = "sk-live-0123456789abcdefghijklmnopqrstuv"
		// A missing executable carries os.ErrNotExist, which must not read as a missing session.
		cause := fmt.Errorf("start adapter: %w: Authorization: Bearer %s", os.ErrNotExist, secret)
		err := fmt.Errorf("prepare prompt runtime: %w", &session.ProviderStartError{Provider: "codex", Cause: cause})
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		RespondError(ctx, StatusForSessionError(err), err, true)
		var payload contract.ErrorPayload
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusConflict || payload.Code != session.ProviderStartFailedCode ||
			!payload.Retryable || payload.Details["provider"] != "codex" || payload.Details["provider_name"] == "" ||
			!strings.Contains(payload.Error, "Retry, or select another provider.") ||
			!strings.Contains(payload.Error, "Your message wasn't sent.") {
			t.Fatalf("provider start refusal = %d %+v", recorder.Code, payload)
		}
		if !strings.Contains(payload.ProviderError, os.ErrNotExist.Error()) ||
			strings.Contains(recorder.Body.String(), secret) {
			t.Fatalf("provider_error = %q, want the redacted cause", payload.ProviderError)
		}
	})
	t.Run("Should refuse a message whose skill left the session", func(t *testing.T) {
		t.Parallel()
		err := fmt.Errorf("session: expand invoked skills: %w: %s", commandpkg.ErrUnavailable, "/review")
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		RespondError(ctx, StatusForSessionError(err), err, true)
		var payload contract.ErrorPayload
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusConflict || payload.Code != "command_unavailable" ||
			!strings.Contains(payload.Error, "/review") {
			t.Fatalf("unavailable skill refusal = %d %+v", recorder.Code, payload)
		}
	})
	t.Run("Should preserve the derive admission code during boot", func(t *testing.T) {
		t.Parallel()
		failure := deriveFailure(admission.ErrStarting, "")
		payload := DeriveErrorPayload(failure)
		if payload.Code != deriveCodeAdmissionUnavailable || !payload.Retryable {
			t.Fatalf("derive boot refusal = %+v", payload)
		}
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		handlers := &BaseHandlers{MaskInternalErrors: true}
		handlers.respondDeriveError(ctx, http.StatusInternalServerError, failure)
		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("derive boot HTTP status = %d", recorder.Code)
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Code != deriveCodeAdmissionUnavailable || !payload.Retryable {
			t.Fatalf("derive boot HTTP payload = %+v", payload)
		}
	})
	t.Run("Should expose boot admission as retryable across HTTP and native tools", func(t *testing.T) {
		t.Parallel()
		failure := fmt.Errorf("prompt admission: %w", admission.ErrStarting)
		if got := StatusForSessionError(failure); got != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", got)
		}
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		RespondError(ctx, http.StatusInternalServerError, failure, true)
		var payload contract.ErrorPayload
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusServiceUnavailable || payload.Code != admission.StartingCode ||
			!payload.Retryable || payload.Error != admission.ErrStarting.Error() {
			t.Fatalf("HTTP status=%d payload=%+v", recorder.Code, payload)
		}
		native := NativeToolError("compozy__session_prompt", failure)
		result := ToolErrorResponseForError(native, StatusForToolError(native), true)
		if string(result.Error.Code) != admission.StartingCode || !result.Error.Retryable ||
			StatusForToolError(native) != http.StatusServiceUnavailable {
			t.Fatalf("native boot error = %+v, %v", result, native)
		}
	})
	t.Run("Should expose an authoritative retryable conflict without masking the provider cause", func(t *testing.T) {
		t.Parallel()
		failure := &session.MCPReloadError{
			Provider:        "codex",
			ClientMessageID: "message-reload",
			Cause:           errors.New("provider launch failed"),
		}
		wrapped := fmt.Errorf("prepare runtime: %w", failure)
		if StatusForSessionError(wrapped) != http.StatusConflict {
			t.Fatal("reload failure mapped to ambiguous server error")
		}
		normalized := normalizeErrorStatus(http.StatusInternalServerError,
			&session.MCPReloadError{Provider: "codex", Cause: compozyconfig.ErrWorkspaceConfigInvalid}, true)
		if normalized.status != http.StatusConflict {
			t.Fatal("wrapped preparation cause overrode authoritative reload refusal")
		}
		payload := ErrorPayloadForError(wrapped)
		if payload.Code != session.MCPReloadFailedCode || !payload.Retryable ||
			payload.ClientMessageID != failure.ClientMessageID ||
			payload.ProviderError != failure.Cause.Error() {
			t.Fatalf("HTTP payload = %+v", payload)
		}
		native := NativeToolError("compozy__session_prompt", wrapped)
		if StatusForToolError(native) != http.StatusConflict {
			t.Fatal("native reload failure lost HTTP status")
		}
		result := ToolErrorResponseForError(native, http.StatusConflict, true)
		if string(result.Error.Code) != payload.Code || !result.Error.Retryable ||
			result.Error.ClientMessageID != payload.ClientMessageID ||
			result.Error.ProviderError != payload.ProviderError {
			t.Fatalf("native payload = %+v", result)
		}
	})
}
