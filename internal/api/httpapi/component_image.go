package httpapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/extensionassets"
	"github.com/compozy/compozy/internal/outboundpolicy"
)

const (
	componentImageTimeout     = 12 * time.Second
	maxComponentImageRequest  = 16 << 10
	maxComponentImageRequests = 6
)

// Only the local browser can request images. Keep signed URLs out of access logs,
// storage, and errors. Neither cookies nor the browser's headers go upstream.
func componentImageHandler() gin.HandlerFunc {
	transport := &http.Transport{
		ForceAttemptHTTP2: true, IdleConnTimeout: 30 * time.Second,
		MaxIdleConns: maxComponentImageRequests, MaxResponseHeaderBytes: 32 << 10,
	}
	return serveComponentImage(transport)
}

func serveComponentImage(transport http.RoundTripper) gin.HandlerFunc {
	policy := outboundpolicy.New(false)
	client := outboundpolicy.NewHTTPClient(&http.Client{
		Transport: transport,
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			// net/http adds the previous URL even when the initial request had no referrer.
			next.Header.Del("Referer")
			return nil
		},
	}, policy, componentImageTimeout, 4)
	slots := make(chan struct{}, maxComponentImageRequests)
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxComponentImageRequest)
		var body contract.ComponentImageRequest
		if c.ShouldBindJSON(&body) != nil {
			core.RespondError(c, http.StatusBadRequest, errors.New("invalid image request"), true)
			return
		}
		destination, err := url.Parse(body.URL)
		if err == nil {
			destination.Fragment, destination.RawFragment = "", ""
		}
		if err != nil || policy.ValidateURL(destination) != nil {
			core.RespondError(c, http.StatusBadRequest, errors.New("a public HTTPS image URL is required"), true)
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), componentImageTimeout)
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			core.RespondError(c, http.StatusBadGateway, errors.New("image request timed out"), true)
			return
		}
		data, media, err := readComponentImage(ctx, client, destination)
		if errors.Is(err, extensionassets.ErrType) || errors.Is(err, extensionassets.ErrTooLarge) {
			core.RespondError(c, http.StatusUnsupportedMediaType, err, true)
			return
		}
		if err != nil {
			core.RespondError(c, http.StatusBadGateway, errors.New("cannot load the image"), true)
			return
		}
		c.Data(http.StatusOK, media, data)
	}
}

func readComponentImage(ctx context.Context, client *http.Client, destination *url.URL) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, destination.String(), http.NoBody)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/webp,image/gif")
	res, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", errors.New("image host returned an error")
	}
	if res.ContentLength > extensionassets.MaxImageBytes {
		return nil, "", extensionassets.ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, extensionassets.MaxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > extensionassets.MaxImageBytes {
		return nil, "", extensionassets.ErrTooLarge
	}
	media, err := extensionassets.ImageType(data)
	if err != nil {
		return nil, "", err
	}
	if raw := res.Header.Get("Content-Type"); raw != "" {
		declared, _, parseErr := mime.ParseMediaType(raw)
		if parseErr != nil || (declared != media && declared != "application/octet-stream") {
			return nil, "", extensionassets.ErrType
		}
	}
	return data, media, nil
}
