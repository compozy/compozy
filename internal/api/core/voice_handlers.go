package core

import (
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/voice"
	"github.com/gin-gonic/gin"
)

// VoiceMultipartOverheadBytes bounds multipart headers and framing around one recording.
const VoiceMultipartOverheadBytes int64 = 64 << 10

var (
	errVoiceDisabled      = errors.New("dictation is off: set session.voice.endpoint to a speech-to-text endpoint")
	errInvalidVoiceUpload = errors.New("invalid voice recording upload")
	errVoiceTooLarge      = errors.New("voice recording exceeds session.voice.max_bytes")
)

// VoiceTranscriptionRequestBodyLimit returns the largest multipart body accepted for one recording.
func VoiceTranscriptionRequestBodyLimit(maxBytes int64) int64 {
	if maxBytes <= 0 {
		return 0
	}
	if maxBytes > math.MaxInt64-VoiceMultipartOverheadBytes {
		return math.MaxInt64
	}
	return maxBytes + VoiceMultipartOverheadBytes
}

// GetVoiceStatus reports whether composer dictation is configured.
func (h *BaseHandlers) GetVoiceStatus(c *gin.Context) {
	cfg := h.Config.Session.Voice
	c.JSON(http.StatusOK, contract.VoiceStatusResponse{
		Enabled:  cfg.Enabled(),
		MaxBytes: cfg.MaxBytes,
		Language: strings.TrimSpace(cfg.Language),
	})
}

// TranscribeVoice forwards one recording, held in memory and never persisted, and returns its text.
func (h *BaseHandlers) TranscribeVoice(c *gin.Context) {
	cfg := h.Config.Session.Voice
	if !cfg.Enabled() {
		h.respondError(c, http.StatusServiceUnavailable, errVoiceDisabled)
		return
	}
	audio, err := readVoiceUpload(c, cfg.MaxBytes)
	if err != nil {
		if errors.Is(err, errVoiceTooLarge) && c.Request.ProtoMajor == 1 {
			// Otherwise net/http drains the unread upload before replying, and a stalled one holds the 413.
			c.Header("Connection", "close")
		}
		h.respondError(c, statusForVoiceError(err), fmt.Errorf("read voice recording: %w", err))
		return
	}
	transcriber, err := voice.NewTranscriber(
		cfg.Endpoint,
		voice.WithModel(cfg.Model),
		voice.WithLanguage(cfg.Language),
		voice.WithPrompt(voice.DefaultPrompt),
		voice.WithTimeout(cfg.Timeout),
	)
	if err != nil {
		h.respondError(c, statusForVoiceError(err), err)
		return
	}
	text, err := transcriber.Transcribe(c.Request.Context(), audio)
	if err != nil {
		h.respondError(c, statusForVoiceError(err), fmt.Errorf("transcribe voice recording: %w", err))
		return
	}
	c.JSON(http.StatusOK, contract.VoiceTranscriptionResponse{Text: text})
}

func readVoiceUpload(c *gin.Context, maxBytes int64) (voice.Audio, error) {
	mediaType, params, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || strings.TrimSpace(params["boundary"]) == "" {
		return voice.Audio{}, fmt.Errorf("%w: requires multipart/form-data with a boundary", errInvalidVoiceUpload)
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, VoiceTranscriptionRequestBodyLimit(maxBytes))
	reader := multipart.NewReader(c.Request.Body, params["boundary"])
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return voice.Audio{}, fmt.Errorf("%w: missing file field", errInvalidVoiceUpload)
		}
		if err != nil {
			return voice.Audio{}, voiceReadError(err)
		}
		if part.FormName() != fileField {
			// Close only drains the skipped field; a broken body surfaces from the next NextPart.
			_ = part.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, maxBytes+1))
		if err != nil {
			return voice.Audio{}, voiceReadError(err)
		}
		// Checked before Close drains the rest, so an oversized upload that stalls is refused now.
		if int64(len(data)) > maxBytes {
			return voice.Audio{}, errVoiceTooLarge
		}
		// The recording is fully read; draining the closing boundary cannot change the result.
		_ = part.Close()
		return voice.Audio{
			Filename:    part.FileName(),
			ContentType: part.Header.Get("Content-Type"),
			Data:        data,
		}, nil
	}
}

func voiceReadError(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errVoiceTooLarge
	}
	return fmt.Errorf("%w: %w", errInvalidVoiceUpload, err)
}

func statusForVoiceError(err error) int {
	switch {
	case errors.Is(err, errVoiceTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, errInvalidVoiceUpload), errors.Is(err, voice.ErrEmptyAudio):
		return http.StatusBadRequest
	case errors.Is(err, voice.ErrNotConfigured):
		return http.StatusServiceUnavailable
	case errors.Is(err, voice.ErrEndpointTimeout):
		return http.StatusGatewayTimeout
	case errors.Is(err, voice.ErrEndpointFailed):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}
