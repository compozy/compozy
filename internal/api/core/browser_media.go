package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/image/draw"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/gin-gonic/gin"
)

const (
	filenameKey = "filename"
	fileField   = "file"
)

type browserMediaService interface {
	Upload(
		context.Context,
		browser.Actor,
		string,
		string,
		func() (browser.UploadFile, error),
	) (browser.ActResult, error)
	Download(context.Context, browser.Actor, string, string) (browser.ArtifactHandle, error)
	PDF(context.Context, browser.Actor, string, string) (browser.PDFDocument, error)
}

var _ browserMediaService = (*browser.Manager)(nil)

type documentUploader interface {
	UploadForDocument(
		context.Context,
		browser.Actor,
		string,
		string,
		uint64,
		func() (browser.UploadFile, error),
	) (browser.ActResult, error)
}
type documentReader interface {
	PDFForDocument(context.Context, browser.Actor, string, string, uint64) (browser.PDFDocument, error)
}

func documentGeneration(c *gin.Context) (uint64, error) {
	value, set := c.GetQuery("document_gen")
	if !set {
		return 0, nil
	}
	gen, err := strconv.ParseUint(value, 10, 64)
	if err != nil || gen == 0 {
		return 0, browserDenied(browser.ErrorCodeInvalidRequest)
	}
	return gen, nil
}

func (h *BaseHandlers) BrowserMedia(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		svc, ok := h.Browser.(browserMediaService)
		if !ok {
			browserError(c, browserDenied(browser.ErrorCodeDisabled))
			return
		}
		a, err := h.browserActor(c, op)
		if err != nil {
			browserError(c, err)
			return
		}
		ctx, tab := c.Request.Context(), c.Param("tab_id")
		switch op {
		case "uploads":
			handleMediaUpload(c, svc, a, tab)
		case "download":
			id := c.Param("download_id")
			if id == "" {
				id = c.Param("id")
			}
			file, err := svc.Download(ctx, a, tab, id)
			if err != nil {
				browserError(c, err)
				return
			}
			defer func() {
				recordBrowserCloseError(c, file.Body.Close())
			}()
			disposition := mime.FormatMediaType("attachment", map[string]string{filenameKey: file.Filename})
			c.DataFromReader(
				http.StatusOK,
				file.Bytes,
				"application/octet-stream",
				file.Body,
				map[string]string{
					"Content-Disposition":    disposition,
					cacheControlHeader:       cacheControlNoStore,
					contentTypeOptionsHeader: contentTypeNoSniff,
				},
			)
		case "pdf":
			gen, err := documentGeneration(c)
			if err != nil {
				browserError(c, err)
				return
			}
			var doc browser.PDFDocument
			if gen == 0 {
				doc, err = svc.PDF(ctx, a, tab, c.Query("doc_id"))
			} else if reader, ok := svc.(documentReader); ok {
				doc, err = reader.PDFForDocument(ctx, a, tab, c.Query("doc_id"), gen)
			} else {
				err = browserDenied(browser.ErrorCodeStaleRef)
			}
			if err != nil {
				browserError(c, err)
				return
			}
			c.DataFromReader(
				http.StatusOK,
				-1,
				doc.ContentType,
				doc.Content,
				map[string]string{
					"Content-Security-Policy": doc.ContentSecurityPolicy,
					cacheControlHeader:        cacheControlNoStore,
					contentTypeOptionsHeader:  contentTypeNoSniff,
				},
			)
		default:
			browserError(c, browserDenied(browser.ErrorCodeInvalidRequest))
		}
	}
}

func mediaUploadError(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok || errors.Is(err, multipart.ErrMessageTooLarge) {
		return &browser.Error{Code: browser.ErrorCodeResultTooLarge, Message: "Reduce the upload size."}
	}
	return browserDenied(browser.ErrorCodeInvalidRequest)
}

func handleMediaUpload(c *gin.Context, svc browserMediaService, a browser.Actor, tab string) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, browser.MaxUploadTotal+(1<<20))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		browserError(c, mediaUploadError(err))
		return
	}
	chooser := c.Query("chooser_id")
	if chooser == "" {
		part, err := reader.NextPart()
		if err != nil || part.FormName() != "chooser_id" || part.FileName() != "" {
			browserError(c, mediaUploadError(err))
			return
		}
		data, err := io.ReadAll(io.LimitReader(part, 257))
		if err != nil || len(data) > 256 || len(data) == 0 {
			browserError(c, mediaUploadError(err))
			return
		}
		chooser = string(data)
	}
	gen, err := documentGeneration(c)
	if err != nil {
		browserError(c, err)
		return
	}
	next := func() (browser.UploadFile, error) {
		part, err := reader.NextPart()
		if err == io.EOF {
			return browser.UploadFile{}, io.EOF
		}
		if err != nil || part.FileName() == "" || (part.FormName() != "files" && part.FormName() != fileField) {
			return browser.UploadFile{}, mediaUploadError(err)
		}
		return browser.UploadFile{Name: part.FileName(), Size: -1, Content: part}, nil
	}
	var result browser.ActResult
	if gen == 0 {
		result, err = svc.Upload(c.Request.Context(), a, tab, chooser, next)
	} else if uploader, ok := svc.(documentUploader); ok {
		result, err = uploader.UploadForDocument(c.Request.Context(), a, tab, chooser, gen, next)
	} else {
		err = browserDenied(browser.ErrorCodeStaleRef)
	}
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok || errors.Is(err, io.ErrUnexpectedEOF) {
			err = mediaUploadError(err)
		}
		browserError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

const maxThumbnailSourceBytes = 32 << 20

func thumbnailWidth(src browser.ArtifactHandle, width string) (int, error) {
	w, err := strconv.Atoi(width)
	if err != nil || (width != "320" && width != "480") || src.MIMEType != "image/png" {
		return 0, browserDenied(browser.ErrorCodeInvalidRequest)
	}
	if src.Bytes > maxThumbnailSourceBytes {
		return 0, browserDenied(browser.ErrorCodeResultTooLarge)
	}
	return w, nil
}

// An artifact without a stored digest cannot identify a cached representation.
func browserThumbnailTag(id, digest, width string) string {
	if digest == "" {
		return ""
	}
	key := sha256.Sum256([]byte(id + "\x00" + digest + "\x00" + width))
	return `W/"` + hex.EncodeToString(key[:]) + `"`
}

func thumbnailMatches(value, tag string) bool {
	for candidate := range strings.SplitSeq(value, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == strings.TrimPrefix(tag, "W/") {
			return true
		}
	}
	return false
}

// BrowserThumbnail reads an authorized PNG. The artifact handler owns the source body.
func BrowserThumbnail(src browser.ArtifactHandle, width string) (browser.ArtifactHandle, error) {
	w, err := thumbnailWidth(src, width)
	if err != nil {
		return browser.ArtifactHandle{}, err
	}
	data, err := io.ReadAll(io.LimitReader(src.Body, maxThumbnailSourceBytes+1))
	if err != nil {
		return browser.ArtifactHandle{}, err
	}
	if len(data) > maxThumbnailSourceBytes {
		return browser.ArtifactHandle{}, browserDenied(browser.ErrorCodeResultTooLarge)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return browser.ArtifactHandle{}, err
	}
	if cfg.Width > wire.MaxFramePixels/cfg.Height {
		return browser.ArtifactHandle{}, browserDenied(browser.ErrorCodeResultTooLarge)
	}
	if cfg.Width > w {
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return browser.ArtifactHandle{}, err
		}
		dst := image.NewRGBA(image.Rect(0, 0, w, max(1, (cfg.Height*w+cfg.Width/2)/cfg.Width)))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return browser.ArtifactHandle{}, err
		}
		data = buf.Bytes()
	}
	return browser.ArtifactHandle{
		MIMEType: src.MIMEType,
		Filename: src.Filename,
		Digest:   src.Digest + "-w" + width,
		Bytes:    int64(len(data)),
		Body:     io.NopCloser(bytes.NewReader(data)),
	}, nil
}
