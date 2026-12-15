package mcp

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hostedRequestIDMeta             = "compozyHostedRequestId"
	mcpSubscriptionsListenMethod    = "subscriptions/listen"
	mcpSubscriptionsAckNotification = "notifications/subscriptions/acknowledged"
)

// hostedSubscriptionGate orders tools/list snapshots behind any previously read
// subscriptions/listen request so async JSON-RPC dispatch cannot miss list_changed.
type hostedSubscriptionGate struct {
	mu      sync.Mutex
	pending map[string]chan struct{}
	closed  bool
}

func newHostedSubscriptionGate() *hostedSubscriptionGate {
	return &hostedSubscriptionGate{pending: make(map[string]chan struct{})}
}

func (g *hostedSubscriptionGate) begin(id string) {
	if g == nil || id == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	if _, exists := g.pending[id]; !exists {
		g.pending[id] = make(chan struct{})
	}
}

func (g *hostedSubscriptionGate) complete(id string) {
	if g == nil || id == "" {
		return
	}
	g.mu.Lock()
	ch, ok := g.pending[id]
	if ok {
		delete(g.pending, id)
	}
	g.mu.Unlock()
	if ok {
		close(ch)
	}
}

func (g *hostedSubscriptionGate) close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	pending := g.pending
	g.pending = nil
	g.mu.Unlock()
	for _, ch := range pending {
		close(ch)
	}
}

func (g *hostedSubscriptionGate) wait(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	if len(g.pending) == 0 {
		g.mu.Unlock()
		return nil
	}
	waiters := make([]chan struct{}, 0, len(g.pending))
	for _, ch := range g.pending {
		waiters = append(waiters, ch)
	}
	g.mu.Unlock()
	for _, ch := range waiters {
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

type hostedIdentityTransport struct {
	sdkmcp.Transport
	trackLists    bool
	subscriptions *hostedSubscriptionGate
}

var _ sdkmcp.Transport = hostedIdentityTransport{}

func (t hostedIdentityTransport) Connect(ctx context.Context) (sdkmcp.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return hostedIdentityConnection{
		Connection:    conn,
		trackLists:    t.trackLists,
		subscriptions: t.subscriptions,
	}, nil
}

type hostedIdentityConnection struct {
	sdkmcp.Connection
	trackLists    bool
	subscriptions *hostedSubscriptionGate
}

var _ sdkmcp.Connection = hostedIdentityConnection{}

func (c hostedIdentityConnection) Read(ctx context.Context) (jsonrpc.Message, error) {
	message, err := c.Connection.Read(ctx)
	if err != nil {
		return nil, err
	}
	request, ok := message.(*jsonrpc.Request)
	if !ok || !request.ID.IsValid() {
		return message, nil
	}
	if c.subscriptions != nil && request.Method == mcpSubscriptionsListenMethod {
		if raw, marshalErr := json.Marshal(request.ID.Raw()); marshalErr == nil {
			c.subscriptions.begin(hostedListID(raw))
		}
		return message, nil
	}
	if c.trackLists && request.Method == mcpToolsListMethod {
		return hostedListRequestIdentity(request)
	}
	if request.Method != mcpToolsCallMethod {
		return message, nil
	}
	var params map[string]jsontext.Value
	if err := json.Unmarshal(request.Params, &params); err != nil || params == nil {
		return message, nil
	}
	meta := make(map[string]any)
	if raw := params["_meta"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &meta); err != nil {
			return message, nil
		}
	}
	if meta == nil {
		meta = make(map[string]any)
	}
	id, err := json.Marshal(request.ID.Raw())
	if err != nil {
		return nil, err
	}
	meta[hostedRequestIDMeta] = string(id)
	params["_meta"], err = json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	copied := *request
	copied.Params, err = json.Marshal(params)
	return &copied, err
}

func (c hostedIdentityConnection) Write(ctx context.Context, message jsonrpc.Message) error {
	err := c.Connection.Write(ctx, message)
	if c.subscriptions != nil {
		if id := hostedSubscriptionCompletionID(message); id != "" {
			c.subscriptions.complete(id)
		}
	}
	return err
}

func (c hostedIdentityConnection) Close() error {
	if c.subscriptions != nil {
		c.subscriptions.close()
	}
	return c.Connection.Close()
}

func hostedSubscriptionCompletionID(message jsonrpc.Message) string {
	switch msg := message.(type) {
	case *jsonrpc.Response:
		if !msg.ID.IsValid() {
			return ""
		}
		raw, err := json.Marshal(msg.ID.Raw())
		if err != nil {
			return ""
		}
		return hostedListID(raw)
	case *jsonrpc.Request:
		if msg.Method != mcpSubscriptionsAckNotification || len(msg.Params) == 0 {
			return ""
		}
		var params struct {
			Meta map[string]jsontext.Value `json:"_meta"`
		}
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			return ""
		}
		return hostedListID(bytes.TrimSpace(params.Meta[sdkmcp.MetaKeySubscriptionID]))
	default:
		return ""
	}
}
