package nativeapps

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type Ticket struct {
	Ticket string `json:"ticket"`
}
type RelayClient struct {
	ClientID string `json:"desktop_client_id"`
	Product  int    `json:"product_wc_id"`
}

type relayTicket struct {
	value   string
	expires time.Time
}

func (s *Service) IssueTicket(profile string, c RelayClient) (Ticket, error) {
	if c.ClientID == "" || c.Product <= 0 || s.connected == nil || !s.connected(profile, c.ClientID) {
		return Ticket{}, Denied()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	token := "rtkt-" + rand.Text()
	s.ticket = relayTicket{token, time.Now().Add(5 * time.Second)}
	return Ticket{Ticket: token}, nil
}

func (s *Service) Redeem(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || token != s.ticket.value || time.Now().After(s.ticket.expires) {
		return false
	}
	s.ticket = relayTicket{}
	return true
}

type frame struct {
	ID      string   `json:"id,omitempty"`
	Command *Command `json:"command,omitempty"`
	Result  *Result  `json:"result,omitempty"`
	Event   string   `json:"event,omitempty"`
}
type relay struct {
	service *Service
	ws      *websocket.Conn
	mu      sync.Mutex
	pending map[string]chan Result
	done    chan struct{}
	cancel  context.CancelFunc
}

func (r *relay) send(ctx context.Context, f frame) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return r.ws.Write(ctx, websocket.MessageText, raw)
}

func (r *relay) Exchange(ctx context.Context, cmd Command) (Result, error) {
	id := rand.Text()
	ch := make(chan Result, 1)
	r.mu.Lock()
	r.pending[id] = ch
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.pending, id); r.mu.Unlock() }()
	// Serialize the final send with Stop and permission changes. Never hold this lock while waiting for a reply.
	r.service.mu.Lock()
	if r.service.driver != r || !r.service.config().Enabled || cmd.Op != OpStatus && cmd.Epoch != r.service.epoch {
		r.service.mu.Unlock()
		return Result{Error: interrupted(0, false)}, nil
	}
	err := r.send(ctx, frame{ID: id, Command: &cmd})
	r.service.mu.Unlock()
	if err != nil {
		return Result{}, err
	}
	select {
	case <-r.done:
		return Result{}, errors.New("desktop relay closed")
	case <-ctx.Done():
		return Result{}, ctx.Err()
	case res := <-ch:
		return res, nil
	}
}

func (r *relay) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := r.send(ctx, frame{Event: OpStop}); err != nil {
		r.cancel()
	}
}

// Serve owns the reader. A disconnected relay cannot receive an old request again.
func (s *Service) Serve(ctx context.Context, ws *websocket.Conn) error {
	ws.SetReadLimit(2 << 20)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &relay{cancel: cancel, service: s, ws: ws, pending: make(map[string]chan Result), done: make(chan struct{})}
	detach := s.Attach(r)
	if detach == nil {
		return Denied()
	}
	defer detach()
	defer close(r.done)
	for {
		kind, raw, err := ws.Read(ctx)
		if err != nil {
			return err
		}
		var msg frame
		if kind != websocket.MessageText || json.Unmarshal(raw, &msg) != nil {
			return Denied()
		}
		if msg.Event == "physical" {
			s.PhysicalInput()
			continue
		}
		if msg.Result == nil || msg.ID == "" {
			return Denied()
		}
		r.mu.Lock()
		reply := r.pending[msg.ID]
		delete(r.pending, msg.ID)
		r.mu.Unlock()
		if reply != nil {
			reply <- *msg.Result
		}
	}
}
