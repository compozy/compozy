// Package proxytest provides a shared CLIProxyAPI fixture for daemon and adapter tests.
package proxytest

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type Response struct {
	Status   int
	Body     string
	Location string
	Headers  map[string]string
}

type Server struct {
	*httptest.Server
	ClientKey, ManagementKey string
	mu                       sync.Mutex
	responses                map[string]Response
	handlers                 map[string]func(*http.Request) Response
	usageURL, usageData      string
	hits                     map[string]int
}

func (*Server) Format(w fmt.State, _ rune) { _, _ = fmt.Fprint(w, "proxytest.Server") }
func value() string                        { b := make([]byte, 20); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{
		ClientKey:     value(),
		ManagementKey: value(),
		hits:          map[string]int{},
		handlers:      map[string]func(*http.Request) Response{},
		responses: map[string]Response{
			"/v1/models": {Status: 200, Body: `{"data":[{"id":"model","owned_by":"openai"}]}`},
			"/v8/management/credentials": {
				Status: 200,
				Body:   `{"files":[{"provider":"codex","name":"example","auth_index":"fixture-index","id_token":{"chatgpt_account_id":"fixture-private"}}]}`,
			},
		},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) Set(path string, r Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.handlers, path)
	s.responses[path] = r
}

// SetHandler registers a dynamic response handler for path after authentication passes.
func (s *Server) SetHandler(path string, fn func(*http.Request) Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn == nil {
		delete(s.handlers, path)
		return
	}
	s.handlers[path] = fn
}

func (s *Server) Hits(path string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.hits[path] }

// SetClientKey updates the expected client key safely while requests may be in flight.
func (s *Server) SetClientKey(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ClientKey = key
}

// ExpectUsage restricts the next API calls to a fixed POST destination and body.
func (s *Server) ExpectUsage(url, data string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usageURL, s.usageData = url, data
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	s.mu.Lock()
	s.hits[path]++
	handler := s.handlers[path]
	response, ok := s.responses[path]
	expected, expectedData := s.usageURL, s.usageData
	clientKey := s.ClientKey
	managementKey := s.ManagementKey
	s.mu.Unlock()
	key := managementKey
	if !strings.HasPrefix(path, "/v8/management/") {
		key = clientKey
	}
	if r.Header.Get("Authorization") != "Bearer "+key &&
		(path != "/v1/messages" || r.Header.Get("X-Api-Key") != clientKey) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if handler != nil {
		response = handler(r)
		ok = true
	} else if path == "/v8/management/requests/api-call" && expected != "" {
		var input struct{ URL, Method, Data string }
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.URL != expected || input.Method != "POST" ||
			input.Data != expectedData {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("X-CPA-VERSION", "8.1.36")
	w.Header().Set("X-CPA-SERVER-ID", "fixture-server")
	if response.Location != "" {
		w.Header().Set("Location", response.Location)
	}
	for name, val := range response.Headers {
		w.Header().Set(name, val)
	}
	w.WriteHeader(response.Status)
	if _, err := io.WriteString(w, response.Body); err != nil {
		return
	}
}
