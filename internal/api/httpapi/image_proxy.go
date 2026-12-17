package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/extensionassets"
	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/gin-gonic/gin"
)

const (
	imageProxyQueryParam    = "url"
	imageProxyTimeout       = 15 * time.Second
	imageProxyMaxRedirects  = 3
	imageProxyMaxBytes      = extensionassets.MaxImageBytes
	imageProxyUpstreamError = "image proxy could not fetch the requested image"
)

// imageProxyHTTPClient is the client surface the proxy needs; *http.Client satisfies it.
type imageProxyHTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// imageProxyError carries the HTTP status the handler should return for a rejected or failed
// upstream image.
type imageProxyError struct {
	Status  int
	Message string
}

func (e *imageProxyError) Error() string { return e.Message }

func (h *Handlers) proxyHTTPClient() imageProxyHTTPClient {
	if h.imageProxyClient != nil {
		return h.imageProxyClient
	}
	return newImageProxyClient()
}

// newImageProxyClient is the strict production outbound client: public HTTPS only, private /
// loopback / link-local destinations refused at URL, redirect, and dial time.
func newImageProxyClient() *http.Client {
	return newImageProxyClientWithPolicy(outboundpolicy.New(false))
}

// newImageProxyClientWithPolicy builds the policy-enforced client and additionally strips
// Referer on every redirect hop. net/http sets Referer before invoking CheckRedirect, so
// deleting it here removes it from the request that is actually sent.
func newImageProxyClientWithPolicy(policy outboundpolicy.Policy) *http.Client {
	client := outboundpolicy.NewHTTPClient(nil, policy, imageProxyTimeout, imageProxyMaxRedirects)
	policyCheckRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := policyCheckRedirect(req, via); err != nil {
			return err
		}
		req.Header.Del("Referer")
		return nil
	}
	return client
}

// ImageProxy serves a remote block image through the same-origin daemon. The daemon performs the
// fetch without browser credentials and enforces the destination, type, size, redirect, and
// time limits from the transcript-component contract (Business Rule 14).
func (h *Handlers) ImageProxy(c *gin.Context) {
	rawURL := strings.TrimSpace(c.Query(imageProxyQueryParam))
	if rawURL == "" {
		respondImageProxyError(
			c,
			&imageProxyError{Status: http.StatusBadRequest, Message: "url query parameter is required"},
		)
		return
	}

	data, media, err := fetchImageProxy(c.Request.Context(), rawURL, h.proxyHTTPClient())
	if err != nil {
		if proxyErr, ok := errors.AsType[*imageProxyError](err); ok {
			respondImageProxyError(c, proxyErr)
			return
		}
		respondImageProxyError(c, &imageProxyError{Status: http.StatusBadGateway, Message: imageProxyUpstreamError})
		return
	}

	headers := c.Writer.Header()
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	headers.Set("Cross-Origin-Resource-Policy", "same-origin")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", "private, no-cache")
	c.Data(http.StatusOK, media, data)
}

func respondImageProxyError(c *gin.Context, proxyErr *imageProxyError) {
	c.AbortWithStatusJSON(proxyErr.Status, contract.ErrorPayload{Error: proxyErr.Message})
}

// fetchImageProxy validates the destination, fetches it with the supplied policy-enforced client,
// and confines the response to a whitelisted image type and the size ceiling. The client owns
// credential stripping and redirect re-validation; this function never forwards request headers.
func fetchImageProxy(ctx context.Context, rawURL string, client imageProxyHTTPClient) ([]byte, string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, "", &imageProxyError{Status: http.StatusBadRequest, Message: "url must be an absolute http(s) URL"}
	}
	// The policy-enforced client rejects plain HTTP for every non-loopback destination and
	// refuses private / loopback / link-local addresses, so production only fetches public HTTPS.
	// Strip credentials embedded in the target URL so the upstream request stays credential-free;
	// a fragment is client-only and must not be forwarded (the policy also rejects it).
	parsed.User = nil
	parsed.Fragment = ""
	parsed.RawFragment = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), http.NoBody)
	if err != nil {
		return nil, "", &imageProxyError{Status: http.StatusBadRequest, Message: "invalid image url"}
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, outboundpolicy.ErrBlockedDestination) || errors.Is(err, outboundpolicy.ErrInsecureTransport) {
			return nil, "", &imageProxyError{Status: http.StatusForbidden, Message: "image destination is not allowed"}
		}
		return nil, "", &imageProxyError{Status: http.StatusBadGateway, Message: imageProxyUpstreamError}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", &imageProxyError{Status: http.StatusBadGateway, Message: imageProxyUpstreamError}
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, imageProxyMaxBytes+1))
	if err != nil {
		return nil, "", &imageProxyError{Status: http.StatusBadGateway, Message: imageProxyUpstreamError}
	}
	if len(data) > imageProxyMaxBytes {
		return nil, "", &imageProxyError{
			Status:  http.StatusRequestEntityTooLarge,
			Message: "image exceeds the 10 MiB limit",
		}
	}

	media, err := extensionassets.ImageType(data)
	if err != nil {
		return nil, "", &imageProxyError{
			Status:  http.StatusUnsupportedMediaType,
			Message: "image must be a PNG, JPEG, WebP or GIF",
		}
	}
	return data, media, nil
}
