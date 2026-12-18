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

const componentImageRoute = "/session-components/image"

// ComponentImageLimits lets the local server reduce its public image budgets.
// Zero values use the production defaults. No caller can raise the safety limits.
type ComponentImageLimits struct {
	Timeout                time.Duration
	IdleConnTimeout        time.Duration
	MaxConcurrent          int
	MaxRequestBytes        int64
	MaxResponseHeaderBytes int64
	MaxImageBytes          int64
	MaxRedirects           int
}

// WithComponentImageLimits reduces image resource limits on this server.
func WithComponentImageLimits(limits ComponentImageLimits) Option {
	return func(s *Server) {
		s.componentImages = limits
	}
}

func imageLimit[T ~int | ~int64](value, ceiling T) T {
	if value <= 0 {
		return ceiling
	}
	return min(value, ceiling)
}

func (l ComponentImageLimits) bounded() ComponentImageLimits {
	return ComponentImageLimits{
		Timeout:                imageLimit(l.Timeout, 12*time.Second),
		IdleConnTimeout:        imageLimit(l.IdleConnTimeout, 30*time.Second),
		MaxConcurrent:          imageLimit(l.MaxConcurrent, 6),
		MaxRequestBytes:        imageLimit(l.MaxRequestBytes, 16<<10),
		MaxResponseHeaderBytes: imageLimit(l.MaxResponseHeaderBytes, 32<<10),
		MaxImageBytes:          imageLimit(l.MaxImageBytes, extensionassets.MaxImageBytes),
		MaxRedirects:           imageLimit(l.MaxRedirects, 4),
	}
}

// The local operator route keeps signed URLs out of access logs,
// storage, and errors. Neither cookies nor the browser's headers go upstream.
func serveComponentImage(options ComponentImageLimits, transport http.RoundTripper) gin.HandlerFunc {
	limits := options.bounded()
	if transport == nil {
		transport = &http.Transport{
			ForceAttemptHTTP2: true, IdleConnTimeout: limits.IdleConnTimeout,
			MaxIdleConns: limits.MaxConcurrent, MaxResponseHeaderBytes: limits.MaxResponseHeaderBytes,
		}
	}
	policy := outboundpolicy.New(false)
	client := outboundpolicy.NewHTTPClient(&http.Client{
		Transport: transport,
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			// net/http adds the previous URL even when the initial request had no referrer.
			next.Header.Del("Referer")
			return nil
		},
	}, policy, limits.Timeout, limits.MaxRedirects)
	slots := make(chan struct{}, limits.MaxConcurrent)
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limits.MaxRequestBytes)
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
		ctx, cancel := context.WithTimeout(c.Request.Context(), limits.Timeout)
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			core.RespondError(c, http.StatusBadGateway, errors.New("image request timed out"), true)
			return
		}
		data, media, err := readComponentImage(ctx, client, destination, limits.MaxImageBytes)
		if errors.Is(err, extensionassets.ErrType) || errors.Is(err, extensionassets.ErrTooLarge) {
			core.RespondError(c, http.StatusUnsupportedMediaType, err, true)
			return
		}
		if err != nil {
			core.RespondError(c, http.StatusBadGateway, errors.New("cannot load the image"), true)
			return
		}
		// Request cancellation cannot interrupt a blocked socket write.
		// net/http clears the deadline after it flushes the response.
		deadline, _ := ctx.Deadline()
		controller := http.NewResponseController(c.Writer)
		if err := controller.SetWriteDeadline(deadline); err != nil &&
			(!errors.Is(err, http.ErrNotSupported) || c.Request.Context().Value(http.ServerContextKey) != nil) {
			core.RespondError(c, http.StatusInternalServerError, errors.New("cannot write the image"), true)
			return
		}
		c.Data(http.StatusOK, media, data)
	}
}

func readComponentImage(
	ctx context.Context,
	client *http.Client,
	destination *url.URL,
	maxBytes int64,
) ([]byte, string, error) {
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
	if res.ContentLength > maxBytes {
		return nil, "", extensionassets.ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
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
