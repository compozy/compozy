package core

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/voice/localmodel"
	"github.com/gin-gonic/gin"
)

var errVoiceModelUnavailable = errors.New("the on-device dictation model has no storage directory")

// voiceModelHolder creates the store on first use, so a daemon that never dictates never touches the disk.
type voiceModelHolder struct {
	once  sync.Once
	store *localmodel.Store
}

func (h *BaseHandlers) voiceModelStore() *localmodel.Store {
	h.voiceModel.once.Do(func() {
		// Derived here instead of stored in HomePaths: one more field makes that struct too large
		// to pass by value (gocritic hugeParam in its callers).
		if home := strings.TrimSpace(h.HomePaths.HomeDir); home != "" {
			h.voiceModel.store = localmodel.NewStore(filepath.Join(home, config.VoiceModelsDirName))
		}
	})
	return h.voiceModel.store
}

func voiceLocalModelPayload(status localmodel.Status) contract.VoiceLocalModelResponse {
	return contract.VoiceLocalModelResponse{
		State:           string(status.State),
		DownloadedBytes: status.Downloaded,
		TotalBytes:      status.Total,
		Error:           status.Error,
	}
}

// GetVoiceLocalModel reports the on-device model download.
func (h *BaseHandlers) GetVoiceLocalModel(c *gin.Context) {
	store := h.voiceModelStore()
	if store == nil {
		h.respondError(c, http.StatusInternalServerError, errVoiceModelUnavailable)
		return
	}
	c.JSON(http.StatusOK, voiceLocalModelPayload(store.Status()))
}

// DownloadVoiceLocalModel starts the download the user agreed to; it returns before the download ends.
func (h *BaseHandlers) DownloadVoiceLocalModel(c *gin.Context) {
	store := h.voiceModelStore()
	if store == nil {
		h.respondError(c, http.StatusInternalServerError, errVoiceModelUnavailable)
		return
	}
	store.Start()
	c.JSON(http.StatusAccepted, voiceLocalModelPayload(store.Status()))
}

// RemoveVoiceLocalModel stops a running download and frees the disk.
func (h *BaseHandlers) RemoveVoiceLocalModel(c *gin.Context) {
	store := h.voiceModelStore()
	if store == nil {
		h.respondError(c, http.StatusInternalServerError, errVoiceModelUnavailable)
		return
	}
	if err := store.Remove(); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, voiceLocalModelPayload(store.Status()))
}

// ReadVoiceLocalModelFile serves one verified model file; names outside the manifest are not found.
func (h *BaseHandlers) ReadVoiceLocalModelFile(c *gin.Context) {
	store := h.voiceModelStore()
	if store == nil {
		h.respondError(c, http.StatusInternalServerError, errVoiceModelUnavailable)
		return
	}
	path, err := store.Path(strings.TrimPrefix(c.Param("file"), "/"))
	switch {
	case errors.Is(err, localmodel.ErrNotReady):
		h.respondError(c, http.StatusConflict, err)
		return
	case errors.Is(err, os.ErrNotExist):
		h.respondError(c, http.StatusNotFound, errors.New("not an on-device dictation model file"))
		return
	case err != nil:
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	// The revision is pinned and every file matched its digest, so the bytes never change.
	c.Header("Cache-Control", "private, max-age=31536000, immutable")
	c.File(path)
}
