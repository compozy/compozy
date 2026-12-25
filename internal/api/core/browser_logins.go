package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/gin-gonic/gin"
)

const (
	browserLoginOperation  = "login-import"
	browserLoginsPath      = "/api/browser/logins"
	browserLoginStartPath  = browserLoginsPath + "/import"
	browserLoginSourcePath = browserLoginsPath + "/source-profiles"
	// The minor release after the browser login import deletes the cookie import routes.
	browserImportRemoval = "v0.10.0"
)

// BrowserLoginService owns the permission table, so both transports give the same refusal.
type BrowserLoginService interface {
	Status(context.Context, importer.Caller) (importer.LoginImportStatus, error)
	SourceProfiles(ctx context.Context, caller importer.Caller, source string) (importer.LoginImportProfiles, error)
	Sites(
		ctx context.Context,
		caller importer.Caller,
		source, sourceProfile string,
	) (importer.LoginImportSites, error)
	Import(context.Context, importer.Caller, importer.LoginImportRequest) (importer.LoginImportStatus, error)
	Operation(ctx context.Context, caller importer.Caller, operationID string) (importer.LoginImportOperation, error)
	Update(context.Context, importer.Caller, importer.LoginImportUpdate) (importer.LoginImportStatus, error)
	Remove(context.Context, importer.Caller) (importer.LoginImportRemoval, error)
	// FinishRemoval repeats only the removals that are still open. It changes no import.
	FinishRemoval(context.Context, importer.Caller) (importer.LoginImportRemoval, error)
	// RetiredImport is the answer to a valid request for the deprecated cookie import.
	RetiredImport(context.Context, importer.Caller) error
}

// browserLoginCaller classifies the identity. The service decides what the identity can do.
func (h *BaseHandlers) browserLoginCaller(c *gin.Context) (importer.Caller, error) {
	ctx := c.Request.Context()
	if _, remote := remotehost.PrincipalFromContext(ctx); remote {
		return importer.Caller{Kind: importer.CallerRemote}, nil
	}
	if _, app := AppTokenFromContext(ctx); app {
		return importer.Caller{Kind: importer.CallerApp}, nil
	}
	credentials := agentCallerCredentialsFromRequest(c)
	actor, err := h.browserActorScope(c, "")
	if err != nil {
		return importer.Caller{}, err
	}
	if hasAgentCallerIdentityCredentials(credentials) {
		actor, err = h.browserAgentActor(ctx, actor, credentials, browserLoginOperation)
		if err != nil {
			// An unknown agent stays an agent. Without a profile it cannot read the coarse state.
			return importer.Caller{Kind: importer.CallerAgent}, nil
		}
		return importer.Caller{Kind: importer.CallerAgent, ProfileID: actor.ProfileID, ID: actor.ID}, nil
	}
	actor, err = h.browserHumanActor(c, actor)
	if err != nil {
		return importer.Caller{}, err
	}
	return importer.Caller{
		Kind:      importer.CallerOperator,
		ProfileID: actor.ProfileID,
		AppWindow: actor.ID != browserOperatorID,
		ID:        actor.ID,
	}, nil
}

func (h *BaseHandlers) browserLogins(
	call func(*gin.Context, importer.Caller) (int, any, error),
) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.BrowserLogins == nil {
			browserError(c, browserDenied(browser.ErrorCodeDisabled))
			return
		}
		c.Header(cacheControlHeader, cacheControlNoStore)
		caller, err := h.browserLoginCaller(c)
		if err != nil {
			browserError(c, err)
			return
		}
		status, value, err := call(c, caller)
		if err != nil {
			browserError(c, err)
			return
		}
		c.JSON(status, value)
	}
}

func (h *BaseHandlers) BrowserLoginStatus() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		status, err := h.BrowserLogins.Status(c.Request.Context(), caller)
		return http.StatusOK, status, err
	})
}

func (h *BaseHandlers) BrowserLoginSourceProfiles() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		profiles, err := h.BrowserLogins.SourceProfiles(c.Request.Context(), caller, c.Query("source"))
		return http.StatusOK, profiles, err
	})
}

func (h *BaseHandlers) BrowserLoginSites() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		sites, err := h.BrowserLogins.Sites(
			c.Request.Context(), caller, c.Query("source"), c.Query("source_profile"),
		)
		return http.StatusOK, sites, err
	})
}

func (h *BaseHandlers) StartBrowserLoginImport() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		req, err := decodeBrowserLogins[contract.BrowserLoginImportRequest](c)
		if err != nil {
			return 0, nil, err
		}
		status, err := h.BrowserLogins.Import(c.Request.Context(), caller, req)
		return http.StatusAccepted, status, err
	})
}

func (h *BaseHandlers) BrowserLoginOperation() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		operation, err := h.BrowserLogins.Operation(c.Request.Context(), caller, c.Param("operation_id"))
		return http.StatusOK, operation, err
	})
}

func (h *BaseHandlers) UpdateBrowserLogins() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		req, err := decodeBrowserLogins[contract.BrowserLoginImportUpdate](c)
		if err != nil {
			return 0, nil, err
		}
		status, err := h.BrowserLogins.Update(c.Request.Context(), caller, req)
		if status.LoginImportDetails != nil && status.OperationID != "" {
			return http.StatusAccepted, status, err
		}
		return http.StatusOK, status, err
	})
}

func (h *BaseHandlers) RemoveBrowserLogins() gin.HandlerFunc {
	return h.browserLogins(func(c *gin.Context, caller importer.Caller) (int, any, error) {
		remove := h.BrowserLogins.Remove
		// A value that nobody can read must not remove the import.
		if value, ok := c.GetQuery("outstanding"); ok {
			outstanding, err := strconv.ParseBool(value)
			if err != nil {
				return 0, nil, browserDenied(browser.ErrorCodeInvalidRequest)
			}
			if outstanding {
				remove = h.BrowserLogins.FinishRemoval
			}
		}
		removal, err := remove(c.Request.Context(), caller)
		return http.StatusOK, removal, err
	})
}

// RetiredBrowserImport parses a request of the cookie import that no shipped host completed.
func (h *BaseHandlers) RetiredBrowserImport() gin.HandlerFunc {
	return func(c *gin.Context) {
		replacement := browserLoginStartPath
		if c.Request.Method == http.MethodGet {
			replacement = browserLoginSourcePath
		}
		c.Header("Deprecation", trueValue)
		c.Header("Warning", `299 CompozyOS "Use `+replacement+` before `+browserImportRemoval+`."`)
		if h.BrowserLogins == nil {
			browserError(c, browserDenied(browser.ErrorCodeDisabled))
			return
		}
		caller, err := h.browserLoginCaller(c)
		operator := caller.Kind == importer.CallerOperator || caller.Kind == importer.CallerRemote
		if err == nil && c.Request.Method != http.MethodGet && operator {
			err = validateRetiredImport(c)
		}
		if err == nil {
			err = h.BrowserLogins.RetiredImport(c.Request.Context(), caller)
		}
		browserError(c, err)
	}
}

// The batch route redeems a consent. The other routes confirm a selection or redeem its consent.
func validateRetiredImport(c *gin.Context) error {
	req, err := decodeBrowserLogins[contract.BrowserImportRequest](c)
	if err != nil {
		return err
	}
	batch := strings.HasSuffix(c.FullPath(), "/import-batch")
	profile, err := url.PathUnescape(c.Param("id"))
	if err != nil || profile == "" || req.Confirm == (req.ImportConsentID != "") || batch && req.Confirm {
		return browserDenied(browser.ErrorCodeInvalidRequest)
	}
	return nil
}

func decodeBrowserLogins[T any](c *gin.Context) (T, error) {
	var req T
	if c.Request.Body == nil {
		return req, browserDenied(browser.ErrorCodeInvalidRequest)
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return req, browserDenied(browser.ErrorCodeInvalidRequest)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return req, browserDenied(browser.ErrorCodeInvalidRequest)
	}
	return req, nil
}
