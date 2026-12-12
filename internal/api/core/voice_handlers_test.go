package core_test

// Suite: composer dictation core handlers
// Invariant: a recording is forwarded once to the configured endpoint and only its text comes back;
// without an endpoint the daemon refuses instead of transcribing on its own.
// Boundary IN: multipart recording upload and the dictation status read.
// Boundary OUT: HTTP route registration, transport body limits, and the speech-to-text engine.

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/gin-gonic/gin"
)

func newVoiceEngine(t *testing.T, voice config.SessionVoiceConfig) *gin.Engine {
	t.Helper()
	cfg := testutil.ConfigForTest(testutil.NewTestHomePaths(t))
	cfg.Session.Voice = voice
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Config: cfg, MaskInternalErrors: false})
	engine := gin.New()
	engine.GET(contract.VoiceStatusPath, handlers.GetVoiceStatus)
	engine.POST(contract.VoiceTranscriptionPath, handlers.TranscribeVoice)
	return engine
}

func newVoiceRequest(t *testing.T, field string, contentType string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(map[string][]string)
	header["Content-Disposition"] = []string{`form-data; name="` + field + `"; filename="recording.webm"`}
	header["Content-Type"] = []string{contentType}
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatalf("CreatePart() error = %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("part.Write() error = %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close() error = %v", err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, contract.VoiceTranscriptionPath, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func serveVoice(engine *gin.Engine, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func TestVoiceHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should report dictation off and refuse recordings without an endpoint", func(t *testing.T) {
		t.Parallel()
		engine := newVoiceEngine(t, config.DefaultSessionVoiceConfig())

		status := serveVoice(
			engine,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, contract.VoiceStatusPath, nil),
		)
		var payload contract.VoiceStatusResponse
		testutil.DecodeJSONResponse(t, status, &payload)
		if status.Code != http.StatusOK || payload.Enabled || payload.MaxBytes != config.DefaultSessionVoiceMaxBytes {
			t.Fatalf("status = %d %#v, want 200 disabled with the default ceiling", status.Code, payload)
		}

		refused := serveVoice(engine, newVoiceRequest(t, "file", "audio/webm", []byte("opus")))
		if refused.Code != http.StatusServiceUnavailable ||
			!strings.Contains(refused.Body.String(), "session.voice.endpoint") {
			t.Fatalf("transcribe = %d %s, want 503 naming session.voice.endpoint", refused.Code, refused.Body.String())
		}
	})

	t.Run("Should forward the recording with its type and return only the text", func(t *testing.T) {
		t.Parallel()
		forwarded := make(chan []byte, 1)
		stt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("ParseMultipartForm() error = %v", err)
				return
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Errorf("FormFile() error = %v", err)
				return
			}
			data, err := io.ReadAll(file)
			if err != nil {
				t.Errorf("read forwarded recording: %v", err)
				return
			}
			if header.Header.Get("Content-Type") != "audio/webm;codecs=opus" || r.FormValue("language") != "pt" {
				t.Errorf("forwarded type %q language %q", header.Header.Get("Content-Type"), r.FormValue("language"))
			}
			forwarded <- data
			if _, err := io.WriteString(w, `{"text":" adicione um botão de microfone "}`); err != nil {
				t.Errorf("write fixture reply: %v", err)
			}
		}))
		t.Cleanup(stt.Close)
		voice := config.DefaultSessionVoiceConfig()
		voice.Endpoint = stt.URL + "/v1/audio/transcriptions"
		voice.Language = "pt"
		engine := newVoiceEngine(t, voice)

		response := serveVoice(engine, newVoiceRequest(t, "file", "audio/webm;codecs=opus", []byte("opus-bytes")))
		var payload contract.VoiceTranscriptionResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if response.Code != http.StatusOK || payload.Text != "adicione um botão de microfone" {
			t.Fatalf("transcribe = %d %#v", response.Code, payload)
		}
		if got := <-forwarded; string(got) != "opus-bytes" {
			t.Fatalf("forwarded bytes = %q, want the uploaded recording", got)
		}
	})

	t.Run("Should refuse an oversized recording without waiting for the rest of the upload", func(t *testing.T) {
		t.Parallel()
		voice := config.DefaultSessionVoiceConfig()
		voice.Endpoint = "http://127.0.0.1:1/v1/audio/transcriptions"
		voice.MaxBytes = 32
		engine := newVoiceEngine(t, voice)
		// The client sends one byte past the ceiling and then stalls without closing the part.
		head := "--edge\r\nContent-Disposition: form-data; name=\"file\"; filename=\"r.webm\"\r\n" +
			"Content-Type: audio/webm\r\n\r\n" + strings.Repeat("x", 33)
		stalled := make(chan struct{})
		t.Cleanup(func() { close(stalled) })
		body := io.MultiReader(strings.NewReader(head), stallingReader(stalled))
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, contract.VoiceTranscriptionPath, body)
		request.Header.Set("Content-Type", "multipart/form-data; boundary=edge")

		answered := make(chan *httptest.ResponseRecorder, 1)
		go func() { answered <- serveVoice(engine, request) }()
		select {
		case response := <-answered:
			if response.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("transcribe = %d %s, want 413", response.Code, response.Body.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("handler waited for the stalled upload instead of refusing it")
		}
	})

	cases := []struct {
		name       string
		field      string
		data       []byte
		stt        http.HandlerFunc
		maxBytes   int64
		timeout    time.Duration
		wantStatus int
	}{
		{
			name:       "Should reject a recording above session.voice.max_bytes",
			field:      "file",
			data:       bytes.Repeat([]byte("x"), 33),
			maxBytes:   32,
			wantStatus: http.StatusRequestEntityTooLarge,
		},
		{
			name:       "Should reject an upload without a file field",
			field:      "audio",
			data:       []byte("opus"),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "Should reject an empty recording",
			field:      "file",
			data:       nil,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:  "Should answer 502 when the endpoint fails",
			field: "file",
			data:  []byte("opus"),
			stt: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantStatus: http.StatusBadGateway,
		},
		{
			name:  "Should answer 504 when the endpoint exceeds the timeout",
			field: "file",
			data:  []byte("opus"),
			stt: func(_ http.ResponseWriter, r *http.Request) {
				// Draining lets the server see the client hang up; that hang-up is the expected drain error.
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Logf("drain request body: %v", err)
				}
				<-r.Context().Done()
			},
			timeout:    50 * time.Millisecond,
			wantStatus: http.StatusGatewayTimeout,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stt := tc.stt
			if stt == nil {
				stt = func(w http.ResponseWriter, _ *http.Request) {
					t.Errorf("endpoint called for a rejected upload")
					w.WriteHeader(http.StatusTeapot)
				}
			}
			server := httptest.NewServer(stt)
			t.Cleanup(server.Close)
			voice := config.DefaultSessionVoiceConfig()
			voice.Endpoint = server.URL
			if tc.maxBytes > 0 {
				voice.MaxBytes = tc.maxBytes
			}
			if tc.timeout > 0 {
				voice.Timeout = tc.timeout
			}
			response := serveVoice(newVoiceEngine(t, voice), newVoiceRequest(t, tc.field, "audio/webm", tc.data))
			if response.Code != tc.wantStatus {
				t.Fatalf("transcribe = %d %s, want %d", response.Code, response.Body.String(), tc.wantStatus)
			}
		})
	}
}

// stallingReader blocks every read until released, like a client that stops sending mid-upload.
type stallingReader chan struct{}

func (r stallingReader) Read([]byte) (int, error) {
	<-r
	return 0, io.EOF
}

// Invariant: the bridge names the transcription route itself and must match this package.
func TestVoiceTranscriptionRouteWaitsAcrossTheBridge(t *testing.T) {
	t.Parallel()
	t.Run("Should give the transcription route the bridge's long header wait", func(t *testing.T) {
		t.Parallel()
		if !computers.WaitsForWork(http.MethodPost, contract.VoiceTranscriptionPath) {
			t.Fatalf("computers.WaitsForWork(POST, %q) = false, want the bridge to wait for transcriptions",
				contract.VoiceTranscriptionPath)
		}
	})
	t.Run("Should keep the usual bridge timeout for the voice status route", func(t *testing.T) {
		t.Parallel()
		if computers.WaitsForWork(http.MethodGet, contract.VoiceStatusPath) {
			t.Fatal("computers.WaitsForWork(GET, voice status) = true, want the usual bridge timeout")
		}
	})
}

func TestVoiceUploadTooLargeOverLiveConnection(t *testing.T) {
	t.Parallel()

	t.Run("Should answer 413 without waiting for a stalled chunked upload to finish", func(t *testing.T) {
		t.Parallel()
		voiceCfg := config.DefaultSessionVoiceConfig()
		voiceCfg.Endpoint = "http://127.0.0.1:1/v1/audio/transcriptions"
		voiceCfg.MaxBytes = 16
		server := httptest.NewServer(newVoiceEngine(t, voiceCfg))
		t.Cleanup(server.Close)

		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		t.Cleanup(func() {
			if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				t.Errorf("close connection: %v", err)
			}
		})
		const boundary = "voiceboundary"
		part := "--" + boundary + "\r\n" +
			"Content-Disposition: form-data; name=\"file\"; filename=\"recording.webm\"\r\n" +
			"Content-Type: audio/webm\r\n\r\n" + strings.Repeat("a", 64)
		// One chunk past the ceiling and no terminating chunk: the client stalls mid-upload.
		request := "POST " + contract.VoiceTranscriptionPath + " HTTP/1.1\r\n" +
			"Host: " + server.Listener.Addr().String() + "\r\n" +
			"Content-Type: multipart/form-data; boundary=" + boundary + "\r\n" +
			"Transfer-Encoding: chunked\r\n\r\n" +
			strconv.FormatInt(int64(len(part)), 16) + "\r\n" + part + "\r\n"
		if _, err := io.WriteString(conn, request); err != nil {
			t.Fatalf("write request: %v", err)
		}
		if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatalf("set read deadline: %v", err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("read response: %v (the 413 waited for the stalled upload)", err)
		}
		t.Cleanup(func() {
			if err := response.Body.Close(); err != nil {
				t.Errorf("close response body: %v", err)
			}
		})
		if response.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", response.StatusCode)
		}
		if !response.Close {
			t.Fatal("response must close the connection instead of draining the upload")
		}
	})
}
