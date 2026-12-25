package download

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const testFileURL = "https://files.example/archive"

func TestClientLimits(t *testing.T) {
	t.Parallel()

	t.Run("Should finish a slow file that takes longer than the timeout of the base client", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			base := &http.Client{
				Timeout: 30 * time.Second,
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					return fileResponse(
						request,
						40,
						io.EOF,
						slices.Repeat([]filePart{{20 * time.Second, "x"}}, 40)...), nil
				}),
			}
			content, err := fetchFile(t.Context(), t, NewClient(base, Limits{}))
			if err != nil || content != strings.Repeat("x", 40) {
				t.Fatalf("slow download = %q, %v, want 40 bytes", content, err)
			}
		})
	})

	t.Run("Should stop a body that sends no more data and report its progress", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			client := NewClient(&http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					return fileResponse(
						request, 40, io.EOF, filePart{time.Second, "half"}, filePart{time.Hour, "late"},
					), nil
				}),
			}, Limits{Stall: 20 * time.Second})
			content, err := fetchFile(t.Context(), t, client)
			interrupted, ok := errors.AsType[*InterruptedError](err)
			if !ok || interrupted.Received != 4 || interrupted.Expected != 40 || interrupted.Elapsed != 21*time.Second {
				t.Fatalf("stalled download error = %#v, want 4 of 40 bytes after 21s", err)
			}
			stalled, ok := errors.AsType[*StallError](err)
			if !ok || stalled.Limit != 20*time.Second || !errors.Is(err, context.DeadlineExceeded) ||
				content != "half" {
				t.Fatalf("stalled download = %q, %v, want a stall after 20s", content, err)
			}
		})
	})

	t.Run("Should stop when the server sends no response header", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			client := NewClient(&http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					<-request.Context().Done()
					return nil, request.Context().Err()
				}),
			}, Limits{Header: 15 * time.Second})
			_, err := fetchFile(t.Context(), t, client)
			if stalled, ok := errors.AsType[*StallError](err); !ok || stalled.Limit != 15*time.Second {
				t.Fatalf("silent server error = %v, want a stall after 15s", err)
			}
		})
	})

	t.Run("Should stop a live transfer at the total limit", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			client := NewClient(&http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					return fileResponse(
						request,
						40,
						io.EOF,
						slices.Repeat([]filePart{{20 * time.Second, "x"}}, 40)...), nil
				}),
			}, Limits{Total: 90 * time.Second})
			content, err := fetchFile(t.Context(), t, client)
			if content != "xxxx" || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("limited download = %q, %v, want 4 bytes and a deadline", content, err)
			}
		})
	})
}

func TestClientResume(t *testing.T) {
	t.Parallel()

	dropped := errors.New("connection reset")

	t.Run("Should continue an interrupted file from the last received byte", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var ranges []string
			client := NewClient(&http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					ranges = append(ranges, request.Header.Get("Range")+request.Header.Get("If-Range"))
					switch len(ranges) {
					case 1:
						return versionedResponse(fileResponse(request, 6, dropped, filePart{0, "ab"}), `"v1"`), nil
					case 2:
						return nil, dropped
					case 3:
						return partialResponse(
							fileResponse(
								request,
								4,
								io.EOF,
								filePart{0, "cd"},
								filePart{time.Hour, "ef"},
							),
							`"v1"`,
							"bytes 2-5/6",
						), nil
					default:
						return partialResponse(
							fileResponse(request, 2, io.EOF, filePart{0, "ef"}), `"v1"`, "bytes 4-5/6",
						), nil
					}
				}),
			}, Limits{})
			content, err := fetchFile(t.Context(), t, client)
			if err != nil || content != "abcdef" {
				t.Fatalf("continued download = %q, %v, want abcdef", content, err)
			}
			if want := []string{"", `bytes=2-"v1"`, `bytes=2-"v1"`, `bytes=4-"v1"`}; !slices.Equal(ranges, want) {
				t.Fatalf("requested ranges = %q, want %q", ranges, want)
			}
		})
	})

	for _, test := range []struct {
		name  string
		first func(*http.Response) *http.Response
		next  func(*http.Response) *http.Response
		calls int
	}{
		{
			name:  "Should refuse the full body of a changed file",
			first: func(response *http.Response) *http.Response { return versionedResponse(response, `"v1"`) },
			next:  func(response *http.Response) *http.Response { return versionedResponse(response, `"v2"`) },
			calls: 2,
		},
		{
			name:  "Should refuse a part of another version",
			first: func(response *http.Response) *http.Response { return versionedResponse(response, `"v1"`) },
			next: func(response *http.Response) *http.Response {
				return partialResponse(response, `"v2"`, "bytes 2-5/6")
			},
			calls: 2,
		},
		{
			name:  "Should refuse a part with another start",
			first: func(response *http.Response) *http.Response { return versionedResponse(response, `"v1"`) },
			next: func(response *http.Response) *http.Response {
				return partialResponse(response, `"v1"`, "bytes 0-5/6")
			},
			calls: 2,
		},
		{
			name:  "Should not continue a file that the server cannot identify",
			first: func(response *http.Response) *http.Response { return versionedResponse(response, `W/"v1"`) },
			calls: 1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				client := NewClient(&http.Client{
					Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
						calls++
						if calls == 1 {
							return test.first(fileResponse(request, 6, dropped, filePart{0, "ab"})), nil
						}
						return test.next(fileResponse(request, 6, io.EOF, filePart{0, "ABCDEF"})), nil
					}),
				}, Limits{})
				content, err := fetchFile(t.Context(), t, client)
				if content != "ab" || !errors.Is(err, dropped) || calls != test.calls {
					t.Fatalf(
						"download = %q, %v after %d requests, want ab and %d requests",
						content,
						err,
						calls,
						test.calls,
					)
				}
			})
		})
	}

	t.Run("Should not connect again after the caller cancels", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(time.Second, cancel)
			calls := 0
			client := NewClient(&http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					calls++
					return versionedResponse(
						fileResponse(request, 6, io.EOF, filePart{0, "ab"}, filePart{time.Hour, "cdef"}), `"v1"`,
					), nil
				}),
			}, Limits{})
			_, err := fetchFile(ctx, t, client)
			if !errors.Is(err, context.Canceled) || calls != 1 {
				t.Fatalf("canceled download error = %v after %d requests, want one canceled request", err, calls)
			}
		})
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

type filePart struct {
	pause time.Duration
	text  string
}

// pacedBody gives each part after its pause and then returns last.
type pacedBody struct {
	ctx   context.Context
	parts []filePart
	last  error
}

func (b *pacedBody) Read(buffer []byte) (int, error) {
	if len(b.parts) == 0 {
		return 0, b.last
	}
	select {
	case <-time.After(b.parts[0].pause):
	case <-b.ctx.Done():
		return 0, b.ctx.Err()
	}
	read := copy(buffer, b.parts[0].text)
	b.parts = b.parts[1:]
	return read, nil
}

func (b *pacedBody) Close() error { return nil }

func fileResponse(request *http.Request, size int64, last error, parts ...filePart) *http.Response {
	return &http.Response{
		StatusCode:    http.StatusOK,
		Header:        make(http.Header),
		Body:          &pacedBody{ctx: request.Context(), parts: parts, last: last},
		ContentLength: size,
		Request:       request,
	}
}

func versionedResponse(response *http.Response, etag string) *http.Response {
	response.Header.Set("Accept-Ranges", "bytes")
	response.Header.Set("ETag", etag)
	return response
}

func partialResponse(response *http.Response, etag, contentRange string) *http.Response {
	response.StatusCode = http.StatusPartialContent
	response.Header.Set("ETag", etag)
	response.Header.Set("Content-Range", contentRange)
	return response
}

func fetchFile(ctx context.Context, t *testing.T, client *http.Client) (string, error) {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, testFileURL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	content, readErr := io.ReadAll(response.Body)
	if err := response.Body.Close(); err != nil {
		t.Errorf("Body.Close() error = %v", err)
	}
	return string(content), readErr
}
