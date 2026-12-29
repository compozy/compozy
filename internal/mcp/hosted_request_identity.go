package mcp

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hostedRequestIDMeta             = "compozyHostedRequestId"
	mcpSubscriptionsListenMethod    = "subscriptions/listen"
	mcpSubscriptionsAckNotification = "notifications/subscriptions/acknowledged"
	mcpToolsListChangedNotification = "notifications/tools/list_changed"
)

// Each stdio proxy has a separate bind. HTTP clients share a bind but receive separate request IDs.
func hostedCallIdentity(bindID, requestID string) string {
	if requestID == "" {
		return ""
	}
	return bindID + "/" + requestID
}

type hostedListVersion struct {
	catalog       uint64
	notifications uint64
}

// hostedListFreshness tracks catalog updates and wire-level tools/list_changed
// notifications so stale tools/list responses never keep a positive cache TTL.
type hostedListFreshness struct {
	mu            sync.Mutex
	catalog       uint64
	notifications uint64
	overflowed    bool
	pending       map[string]hostedListVersion
}

func newHostedListFreshness() *hostedListFreshness {
	return &hostedListFreshness{pending: make(map[string]hostedListVersion)}
}

func (f *hostedListFreshness) advanceCatalog() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.catalog++
	f.mu.Unlock()
}

func (f *hostedListFreshness) noteListChanged() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.notifications++
	f.mu.Unlock()
}

func (f *hostedListFreshness) snapshot(id string) hostedListVersion {
	if f == nil {
		return hostedListVersion{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	version := hostedListVersion{catalog: f.catalog, notifications: f.notifications}
	if id != "" {
		if f.pending == nil {
			f.pending = make(map[string]hostedListVersion)
		}
		if _, exists := f.pending[id]; !exists && len(f.pending) >= hostedListPageLimit {
			f.overflowed = true
			clear(f.pending)
		}
		f.pending[id] = version
	}
	return version
}

func (f *hostedListFreshness) stale(version hostedListVersion) bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.catalog != version.catalog || f.notifications != version.notifications
}

func (f *hostedListFreshness) consumeStale(id string) bool {
	if f == nil || id == "" {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	version, ok := f.pending[id]
	if !ok {
		return f.overflowed
	}
	delete(f.pending, id)
	return f.catalog != version.catalog || f.notifications != version.notifications
}

func (f *hostedListFreshness) prepareWrite(message jsonrpc.Message) jsonrpc.Message {
	if f == nil {
		return message
	}
	switch msg := message.(type) {
	case *jsonrpc.Request:
		if msg.Method == mcpToolsListChangedNotification {
			f.noteListChanged()
		}
		return message
	case *jsonrpc.Response:
		if f.consumeStale(hostedResponseID(msg)) {
			return uncachedHostedListResponse(msg)
		}
		return message
	default:
		return message
	}
}

func (f *hostedListFreshness) reset() {
	if f == nil {
		return
	}
	f.mu.Lock()
	clear(f.pending)
	f.overflowed = false
	f.mu.Unlock()
}

func hostedResponseID(resp *jsonrpc.Response) string {
	if resp == nil || !resp.ID.IsValid() {
		return ""
	}
	raw, err := json.Marshal(resp.ID.Raw())
	if err != nil {
		return ""
	}
	return hostedListID(raw)
}

func uncachedHostedListResponse(resp *jsonrpc.Response) *jsonrpc.Response {
	if resp == nil || resp.Error != nil || len(resp.Result) == 0 {
		return resp
	}
	var payload map[string]jsontext.Value
	if err := json.Unmarshal(resp.Result, &payload); err != nil || payload == nil {
		return resp
	}
	if _, hasTools := payload["tools"]; !hasTools {
		return resp
	}
	rawTTL, hasTTL := payload["ttlMs"]
	if !hasTTL || bytes.Equal(bytes.TrimSpace(rawTTL), []byte("0")) {
		return resp
	}
	payload["ttlMs"] = jsontext.Value("0")
	encoded, err := json.Marshal(payload)
	if err != nil {
		return resp
	}
	copied := *resp
	copied.Result = encoded
	return &copied
}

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
	freshness     *hostedListFreshness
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
		freshness:     t.freshness,
		writeMu:       new(sync.Mutex),
	}, nil
}

type hostedIdentityConnection struct {
	sdkmcp.Connection
	trackLists    bool
	subscriptions *hostedSubscriptionGate
	freshness     *hostedListFreshness
	writeMu       *sync.Mutex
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
	if (c.trackLists || c.freshness != nil) && request.Method == mcpToolsListMethod {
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
	if c.writeMu != nil {
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
	}
	if c.freshness != nil {
		message = c.freshness.prepareWrite(message)
	}
	err := c.Connection.Write(ctx, message)
	if c.subscriptions != nil {
		if id := hostedSubscriptionCompletionID(message); id != "" {
			c.subscriptions.complete(id)
		}
	}
	if err != nil {
		return fmt.Errorf("mcp: write hosted identity message: %w", err)
	}
	return nil
}

func (c hostedIdentityConnection) Close() error {
	if c.subscriptions != nil {
		c.subscriptions.close()
	}
	if c.freshness != nil {
		c.freshness.reset()
	}
	if err := c.Connection.Close(); err != nil {
		return fmt.Errorf("mcp: close hosted identity connection: %w", err)
	}
	return nil
}

func hostedSubscriptionCompletionID(message jsonrpc.Message) string {
	switch msg := message.(type) {
	case *jsonrpc.Response:
		return hostedResponseID(msg)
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
