package core

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/projectfiles"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

const (
	// FilePreviewRoute serves preview bytes. Its token is the request's only credential.
	FilePreviewRoute = contract.FilePreviewPathPrefix + ":token/*path"

	// filePreviewContentSecurityPolicy runs the page in an opaque origin, also in a top-level tab.
	// allow-same-origin must never join this list: it would give the page the CompozyOS API.
	filePreviewContentSecurityPolicy = "sandbox allow-scripts allow-forms allow-popups allow-modals " +
		"allow-downloads; frame-ancestors 'self'"
)

var errFilePreviewGone = errors.New("the preview does not exist or is expired")

func (h *BaseHandlers) CreateFilePreview(c *gin.Context) { h.createFilePreview(c, "") }
func (h *BaseHandlers) CreateWorktreeFilePreview(c *gin.Context) {
	h.createFilePreview(c, c.Param("worktree_id"))
}

func (h *BaseHandlers) createFilePreview(c *gin.Context, worktreeID string) {
	// The URL outlives the request, so a revoked app token would keep its read access.
	if _, app := AppTokenFromContext(c.Request.Context()); app {
		RespondAppTokenError(c, apptoken.ErrRouteForbidden, true)
		return
	}
	var request contract.FilePreviewRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondSessionFilesError(c, http.StatusBadRequest, "invalid_request", err)
		return
	}
	root, ok := h.projectFileRootFor(c, worktreeID)
	if !ok {
		return
	}
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	if err := projectfiles.ValidatePath(request.Path); err != nil {
		h.projectFileError(c, err)
		return
	}
	// A browser normalizes the URL, so the grant holds the normalized path too.
	entry := path.Clean(request.Path)
	file, err := h.FileTree.Open(c.Request.Context(), root, entry)
	if err != nil {
		h.projectFileError(c, err)
		return
	}
	h.closeProjectFileStream(file)
	if _, kind, _ := projectfiles.PreviewMediaType(entry); kind != projectfiles.PreviewKindDocument {
		h.respondSessionFilesError(
			c, http.StatusUnprocessableEntity, "not_html", errors.New("only .html and .htm files have a preview"),
		)
		return
	}
	issue, err := h.filePreviews.issue(scope, root, entry, file.Facts())
	if err != nil {
		h.projectFileError(c, err)
		return
	}
	revision, err := h.filePreviewRevision(c.Request.Context(), root, issue)
	if errors.Is(err, errFilePreviewGone) {
		h.respondSessionFilesError(c, http.StatusNotFound, "preview_not_found", err)
		return
	}
	if err != nil {
		h.projectFileError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, contract.FilePreviewResponse{Preview: contract.FilePreviewPayload{
		URL:       contract.FilePreviewPathPrefix + issue.token + "/" + escapeFilePath(entry),
		ExpiresAt: issue.expiresAt,
		Revision:  revision,
	}})
}

// filePreviewRevision compares the files that the page asked for with their state on disk.
func (h *BaseHandlers) filePreviewRevision(
	ctx context.Context, root projectfiles.Root, issue filePreviewIssue,
) (string, error) {
	names := slices.Collect(maps.Keys(issue.files))
	facts, err := h.FileTree.Stat(ctx, root, names)
	if err != nil {
		return "", err
	}
	current := make(map[string]projectfiles.FileFacts, len(names))
	for index, name := range names {
		current[name] = facts[index]
	}
	revision, live := h.filePreviews.refresh(issue.token, issue.files, current)
	if !live {
		return "", errFilePreviewGone
	}
	return revision, nil
}

func escapeFilePath(name string) string {
	segments := strings.Split(name, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

// ServeFilePreview streams one file of a granted preview to the isolated page.
func (h *BaseHandlers) ServeFilePreview(c *gin.Context) {
	headers := c.Writer.Header()
	headers.Set("Content-Security-Policy", filePreviewContentSecurityPolicy)
	headers.Set("Cross-Origin-Resource-Policy", "cross-origin")
	headers.Set(contentTypeOptionsHeader, contentTypeNoSniff)
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", "no-store")

	token := c.Param("token")
	grant, ok := h.filePreviews.lookup(token)
	if !ok {
		h.respondSessionFilesError(c, http.StatusNotFound, "preview_not_found", errFilePreviewGone)
		return
	}
	if err := h.checkFilePreviewRoot(c.Request.Context(), &grant); err != nil {
		if errors.Is(err, errFilePreviewGone) {
			h.filePreviews.revoke(token)
			h.respondSessionFilesError(c, http.StatusNotFound, "preview_not_found", err)
			return
		}
		h.projectFileError(c, err)
		return
	}
	destination := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Dest")))
	name := strings.TrimPrefix(c.Param("path"), "/")
	if !filePreviewAllows(destination, grant.key.entry, name) {
		h.filePreviewForbidden(c)
		return
	}
	file, err := h.FileTree.Open(c.Request.Context(), grant.root, name)
	if err != nil {
		if errors.Is(err, projectfiles.ErrNotFound) {
			h.filePreviews.record(token, path.Clean(name), projectfiles.FileFacts{})
		}
		h.projectFileError(c, err)
		return
	}
	defer h.closeProjectFileStream(file)
	// A symlink must not give a refused file an allowed name.
	if !filePreviewAllows(destination, grant.target, file.ResolvedPath) {
		h.filePreviewForbidden(c)
		return
	}
	h.filePreviews.record(token, path.Clean(name), file.Facts())
	// The answer depends on the destination; no-store keeps it from serving another request.
	if filePreviewShares(destination, grant.key.entry, name) &&
		filePreviewShares(destination, grant.target, file.ResolvedPath) {
		headers.Set("Access-Control-Allow-Origin", "*")
	}
	mediaType, kind, _ := projectfiles.PreviewMediaType(name)
	if kind == projectfiles.PreviewKindDocument && destination != fetchDestinationEmpty {
		h.serveFilePreviewDocument(c, file)
		return
	}
	headers.Set("Content-Type", mediaType)
	http.ServeContent(c.Writer, c.Request, "", file.ModTime, file.Content)
}

func (h *BaseHandlers) filePreviewForbidden(c *gin.Context) {
	h.respondSessionFilesError(
		c, http.StatusForbidden, "preview_forbidden", errors.New("the preview cannot load this file"),
	)
}

// checkFilePreviewRoot repeats the authorization of the grant, so removing or moving the workspace or
// the worktree on any transport ends its previews at once.
func (h *BaseHandlers) checkFilePreviewRoot(ctx context.Context, grant *filePreviewGrant) error {
	registration, err := h.Workspaces.ResolveRegistration(ctx, grant.root.WorkspaceID)
	if errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
		return errFilePreviewGone
	}
	if err != nil {
		return projectfiles.ErrRootUnavailable
	}
	current := projectfiles.Root{AbsPath: registration.RootDir}
	if grant.root.Kind == projectfiles.RootKindWorktree {
		item, err := h.Worktrees.Resolve(ctx, grant.root.WorkspaceID, grant.root.WorktreeID)
		if errors.Is(err, worktree.ErrNotFound) {
			return errFilePreviewGone
		}
		if err != nil {
			return projectfiles.ErrRootUnavailable
		}
		if !grant.key.scope.Matches(item.ProfileID) {
			return errFilePreviewGone
		}
		current.AbsPath = item.Path
	}
	current, err = projectfiles.CanonicalRoot(current)
	if err != nil {
		return err
	}
	if current.AbsPath != grant.root.AbsPath {
		return errFilePreviewGone
	}
	return nil
}

func (h *BaseHandlers) serveFilePreviewDocument(c *gin.Context, file projectfiles.OpenedFile) {
	document, err := newFilePreviewDocument(file)
	if err != nil {
		h.logFilePreviewEnd(err)
		h.projectFileError(c, projectfiles.ErrNotFound)
		return
	}
	headers := c.Writer.Header()
	headers.Set("Content-Type", document.contentType)
	if document.size >= 0 {
		headers.Set("Content-Length", strconv.FormatInt(document.size, 10))
	}
	c.Status(http.StatusOK)
	c.Writer.WriteHeaderNow()
	if c.Request.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(c.Writer, document.body); err != nil {
		h.logFilePreviewEnd(err)
	}
}

// logFilePreviewEnd names only the cause: the error of a file read carries the host path.
func (h *BaseHandlers) logFilePreviewEnd(err error) {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	}
	logger := slog.Default()
	if h.Logger != nil {
		logger = h.Logger
	}
	logger.Debug("file preview stream ended early", handlersOperationKey, "readFilePreview", "error", err)
}
