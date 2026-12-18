package core

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"

	"github.com/compozy/compozy/internal/browser"
	"github.com/gin-gonic/gin"
)

const (
	filenameKey              = "filename"
	fileField                = "file"
	cacheControlHeader       = "Cache-Control"
	contentTypeOptionsHeader = "X-Content-Type-Options"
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
				if err := file.Body.Close(); err != nil {
					_ = c.Error(err)
				}
			}()
			disposition := mime.FormatMediaType("attachment", map[string]string{filenameKey: file.Filename})
			c.DataFromReader(
				http.StatusOK,
				file.Bytes,
				"application/octet-stream",
				file.Body,
				map[string]string{
					"Content-Disposition":    disposition,
					cacheControlHeader:       "no-store",
					contentTypeOptionsHeader: "nosniff",
				},
			)
		case "pdf":
			doc, err := svc.PDF(ctx, a, tab, c.Query("doc_id"))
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
					cacheControlHeader:        "no-store",
					contentTypeOptionsHeader:  "nosniff",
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
	result, err := svc.Upload(c.Request.Context(), a, tab, chooser, func() (browser.UploadFile, error) {
		part, err := reader.NextPart()
		if err == io.EOF {
			return browser.UploadFile{}, io.EOF
		}
		if err != nil || part.FileName() == "" || (part.FormName() != "files" && part.FormName() != fileField) {
			return browser.UploadFile{}, mediaUploadError(err)
		}
		return browser.UploadFile{Name: part.FileName(), Size: -1, Content: part}, nil
	})
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok || errors.Is(err, io.ErrUnexpectedEOF) {
			err = mediaUploadError(err)
		}
		browserError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
