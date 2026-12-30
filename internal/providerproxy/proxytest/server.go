// Package proxytest provides a shared CLIProxyAPI fixture for daemon and adapter tests.
package proxytest

import (
	"crypto/rand"
	"encoding/hex"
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
}

type Server struct {
	*httptest.Server
	ClientKey, ManagementKey string
	mu                       sync.Mutex
	responses                map[string]Response
	hits                     map[string]int
}

func (*Server) Format(w fmt.State, _ rune) { _, _ = fmt.Fprint(w, "proxytest.Server") }
func value() string                        { b := make([]byte, 20); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{ClientKey: value(), ManagementKey: value(), hits: map[string]int{}, responses: map[string]Response{
		"/v1/models": {200, `{"data":[{"id":"model","owned_by":"openai"}]}`, ""},
		"/v8/management/credentials": {
			200,
			`{"files":[{"provider":"codex","name":"example","auth_index":"fixture-index","id_token":{"chatgpt_account_id":"fixture-private"}}]}`,
			"",
		},
	}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) Set(path string, r Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responses[path] = r
}

func (s *Server) Hits(path string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.hits[path] }
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	s.mu.Lock()
	s.hits[path]++
	response, ok := s.responses[path]
	s.mu.Unlock()
	key := s.ManagementKey
	if !strings.HasPrefix(path, "/v8/management/") {
		key = s.ClientKey
	}
	if r.Header.Get("Authorization") != "Bearer "+key &&
		(path != "/v1/messages" || r.Header.Get("X-Api-Key") != s.ClientKey) {
		w.WriteHeader(http.StatusUnauthorized)
		return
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
	w.WriteHeader(response.Status)
	_, _ = io.WriteString(w, response.Body)
}
