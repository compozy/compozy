// Package cdp multiplexes flattened Chromium sessions over one debugging pipe.
package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"

	"github.com/chromedp/cdproto/target"
)

const MaxFrameSize = 64 << 20

var (
	ErrFrameTooLarge = errors.New("CDP frame exceeds the size limit")
	ErrDisconnected  = errors.New("CDP pipe disconnected")
	ErrEventOverflow = errors.New("CDP event queue is full")
)

// PipeTransport.Close must interrupt reads and writes.
type PipeTransport interface{ io.ReadWriteCloser }

type Event struct {
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	Order     uint64          `json:"-"`
}

type message struct {
	Event
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type request struct {
	ctx              context.Context
	scope            *Session
	id, epoch        uint64
	session, method  string
	frame            []byte
	reply            chan response
	mutation         bool
	dialogPaused     bool
	waitingForSignIn bool
	fenceRelease     *inputKey
	releaseForClose  bool
	releaseObserved  bool
	pausedRequestID  string
	lateFence        bool
	inputRelease     bool
	lateMetrics      func()
	stopLate         func() bool
}

type response struct {
	result json.RawMessage
	err    error
}

type Client struct {
	*Session
	pipe        PipeTransport
	seq         atomic.Uint64
	writes      chan *request
	done        chan struct{}
	workers     sync.WaitGroup
	mu          sync.Mutex
	pending     map[uint64]*request
	dialogs     map[string]bool
	crashed     map[string]bool
	holders     map[*Session]struct{}
	fences      map[*pendingFence]struct{}
	subscribers map[chan Event]eventFilter
	eventOrder  uint64
	err         error
	closeErr    error
	once        sync.Once
	limit       int
}

var _ io.Closer = (*Client)(nil)

func New(pipe PipeTransport) *Client { return newClient(pipe, MaxFrameSize) }

func newClient(pipe PipeTransport, limit int) *Client {
	c := &Client{
		pipe: pipe, limit: limit, writes: make(chan *request), done: make(chan struct{}),
		pending: make(map[uint64]*request), subscribers: make(map[chan Event]eventFilter),
		holders: make(map[*Session]struct{}), fences: make(map[*pendingFence]struct{}),
	}
	c.Session = c.NewSession("")
	c.workers.Go(c.read)
	c.workers.Go(c.write)
	return c
}

// NewSession gives a page and its child targets an independent control fence.
func (c *Client) NewSession(root string) *Session {
	return &Session{client: c, root: root, held: make(map[inputKey]release), generation: 1}
}

func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) shutdown(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		close(c.done)
		for ch := range c.subscribers {
			close(ch)
		}
		clear(c.subscribers)
		for _, r := range c.pending {
			if r.mutation && !r.dialogPaused {
				r.scope.finishMutation()
			}
			if r.stopLate != nil {
				r.stopLate()
			}
		}
		clear(c.pending)
		clear(c.holders)
		c.mu.Unlock()
		c.closeErr = c.pipe.Close()
	})
}

func (c *Client) Close() error {
	c.shutdown(ErrDisconnected)
	c.workers.Wait()
	return c.closeErr
}

func readFrame(reader *bufio.Reader, limit int) ([]byte, error) {
	var frame []byte
	for {
		part, err := reader.ReadSlice(0)
		if err == nil {
			part = part[:len(part)-1]
		}
		if len(part) > limit-len(frame) {
			return nil, ErrFrameTooLarge
		}
		frame = append(frame, part...)
		if err == nil {
			return frame, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

func (c *Client) read() {
	reader := bufio.NewReader(c.pipe)
	for {
		data, err := readFrame(reader, c.limit)
		if err != nil {
			c.shutdown(errors.Join(ErrDisconnected, err))
			return
		}
		var m message
		if err := json.Unmarshal(data, &m); err != nil {
			c.shutdown(errors.Join(ErrDisconnected, err))
			return
		}
		if err := c.receive(m); err != nil {
			c.shutdown(err)
			return
		}
	}
}

func (c *Client) receive(m message) error {
	var replay func()
	c.mu.Lock()
	defer func() {
		c.mu.Unlock()
		if replay != nil {
			replay()
		}
	}()
	if m.ID == 0 {
		c.observeReleaseLocked(m.Event)
		return c.publishLocked(m.Event)
	}
	r := c.pending[m.ID]
	// Chromium omits the session ID when it rejects a command for a session that already ended.
	if r == nil || r.session != m.SessionID && (m.SessionID != "" || m.Error == nil) {
		return nil
	}
	// A successful debugger reply can precede the first request. Keep
	// observing this child until Fetch pauses, it detaches or the caller leaves.
	if r.releaseForClose && m.Error == nil {
		return nil
	}
	delete(c.pending, m.ID)
	if r.lateMetrics != nil {
		if r.stopLate() && m.Error == nil {
			replay = r.lateMetrics
		}
		return nil
	}
	if r.lateFence {
		m.Result = nil
	}
	if m.Error != nil && r.inputRelease && r.scope.fence != nil {
		r.scope.fence.cancel()
	}
	res := response{result: m.Result}
	if m.Error != nil {
		res.err = commandFailure(r, m.Error.Code, m.Error.Message)
	}
	if r.dialogPaused {
		res.err = ErrDialogPending
	} else if r.mutation {
		r.scope.complete(r, &res)
	}
	r.reply <- res
	return nil
}

// Retire display notifications with their targets. Only a rejected page can
// finish its debugger release on a Fetch event or detach.
func (c *Client) observeReleaseLocked(e Event) {
	const pausedEvent = "Fetch.requestPaused"
	sid := e.SessionID
	release := true
	switch e.Method {
	case "Fetch.authRequired":
		c.navigationSignInLocked(e)
		return
	case "Page.javascriptDialogOpening", "Page.javascriptDialogClosed":
		c.dialogChangedLocked(sid, e.Method == "Page.javascriptDialogOpening")
		return
	case "Target.detachedFromTarget":
		var detached struct{ SessionID string }
		if json.Unmarshal(e.Params, &detached) != nil || detached.SessionID == "" {
			return
		}
		sid = detached.SessionID
	case "Inspector.targetReloadedAfterCrash":
		delete(c.crashed, sid)
		return
	case "Inspector.targetCrashed", "Inspector.detached":
		release = false
	case pausedEvent:
	default:
		return
	}
	if e.Method != pausedEvent {
		c.endRendererLocked(sid, e.Method == "Inspector.targetCrashed")
	}
	if release && sid != "" {
		c.completeReleasesLocked(e, sid, e.Method == pausedEvent)
	}
}

func (c *Client) completeReleasesLocked(e Event, sid string, pausedRequest bool) {
	for _, r := range c.pending {
		if r.session != sid || !r.releaseForClose || r.releaseObserved {
			continue
		}
		if pausedRequest {
			var paused struct{ RequestID string }
			if json.Unmarshal(e.Params, &paused) != nil || paused.RequestID == "" {
				continue
			}
			r.pausedRequestID = paused.RequestID
		}
		r.releaseObserved = true
		if r.frame == nil {
			c.finishReleaseLocked(r)
		}
	}
}

func (c *Client) finishReleaseLocked(r *request) {
	if c.pending[r.id] == r {
		delete(c.pending, r.id)
		r.reply <- response{}
	}
}

func (c *Client) write() {
	for {
		select {
		case <-c.done:
			return
		case r := <-c.writes:
			if err := c.admit(r); err != nil {
				r.reply <- response{err: err}
				continue
			}
			n, err := c.pipe.Write(r.frame)
			if err == nil && n != len(r.frame) {
				err = io.ErrShortWrite
			}
			if err != nil {
				c.shutdown(errors.Join(ErrDisconnected, err))
				return
			}
			c.mu.Lock()
			r.frame = nil
			if r.releaseObserved {
				c.finishReleaseLocked(r)
			}
			c.mu.Unlock()
		}
	}
}

func (c *Client) admit(r *request) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if err := r.rejection(); err != nil {
		return err
	}
	if err := c.admitRendererLocked(r); err != nil {
		return err
	}
	if key := r.fenceRelease; key != nil {
		p, held := r.scope.held[*key]
		if !held {
			return ErrInputInterrupted
		}
		if c.dialogs[r.session] || p.dialog != nil {
			return ErrDialogPending
		}
	}
	if r.mutation {
		blocked := c.dialogs[r.session] && blocksOnDialog(r.method)
		r.scope.recordInput(r, blocked)
		if blocked {
			return ErrDialogPending
		}
		r.scope.startMutation()
	}
	c.pending[r.id] = r
	return nil
}

func (s *Session) Call(ctx context.Context, session string, epoch uint64, method string, params, result any) error {
	err := s.call(ctx, session, epoch, method, params, result, isMutation(method))
	if err == nil && method == answerDialog {
		return s.releaseDeferred(ctx, session, epoch)
	}
	return err
}

func (s *Session) call(
	ctx context.Context,
	session string,
	epoch uint64,
	method string,
	params, result any,
	mutation bool,
) error {
	return s.send(&request{
		ctx: ctx, scope: s, epoch: epoch, session: session, method: method, mutation: mutation,
	}, params, result)
}

// ReleaseForClose cancels the first request of a rejected page before
// disposal. Chromium can continue an unresolved request on debugger detach.
func (s *Session) ReleaseForClose(ctx context.Context, session string) error {
	r := &request{
		ctx: ctx, scope: s, session: session, method: "Runtime.runIfWaitingForDebugger", releaseForClose: true,
	}
	if err := s.send(r, nil, nil); err != nil && !errors.Is(err, ErrTargetDetached) {
		return err
	}
	if r.pausedRequestID == "" {
		return nil // The target detached.
	}
	return s.Call(ctx, session, 0, "Fetch.failRequest", map[string]string{
		"requestId": r.pausedRequestID, "errorReason": "BlockedByClient",
	}, nil)
}

// ResumeWithUserAgent writes both commands in order. A paused renderer can defer
// its emulation reply until resume. Fetch already holds the first request.
func (s *Session) ResumeWithUserAgent(ctx context.Context, session string, identity map[string]any) error {
	override := &request{ctx: ctx, scope: s, session: session, method: "Emulation.setUserAgentOverride"}
	if err := s.enqueue(override, identity); err != nil {
		return err
	}
	err := s.Call(ctx, session, 0, "Runtime.runIfWaitingForDebugger", nil, nil)
	return errors.Join(s.awaitReply(override, nil), err)
}

func (s *Session) send(r *request, params, result any) error {
	if err := s.enqueue(r, params); err != nil {
		return err
	}
	return s.awaitReply(r, result)
}

func (s *Session) enqueue(r *request, params any) error {
	ctx := r.ctx
	c := s.client
	c.mu.Lock()
	err := r.rejection()
	c.mu.Unlock()
	if err != nil {
		return err
	}
	id := c.seq.Add(1)
	data, err := json.Marshal(struct {
		ID      uint64 `json:"id"`
		Session string `json:"sessionId,omitempty"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{id, r.session, r.method, params})
	if err != nil {
		return err
	}
	if len(data) > c.limit {
		return ErrFrameTooLarge
	}
	data = append(data, 0)
	r.id = id
	r.frame = data
	r.reply = make(chan response, 1)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return c.err
	case c.writes <- r:
		return nil
	}
}

func (s *Session) awaitReply(r *request, result any) error {
	ctx, c := r.ctx, s.client
	select {
	case <-ctx.Done():
		c.cancelRequest(r)
		return ctx.Err()
	case <-c.done:
		if r.mutation {
			return errors.Join(ErrControlLost, c.err)
		}
		return c.err
	case reply := <-r.reply:
		if reply.err != nil || result == nil {
			return reply.err
		}
		return json.Unmarshal(reply.result, result)
	}
}

// SetAutoAttach keeps new targets paused until the guard calls Runtime.runIfWaitingForDebugger.
func (s *Session) SetAutoAttach(ctx context.Context, session string) error {
	flatten := true
	params := target.SetAutoAttachParams{AutoAttach: true, WaitForDebuggerOnStart: true, Flatten: &flatten}
	return s.Call(ctx, session, 0, target.CommandSetAutoAttach, params, nil)
}
