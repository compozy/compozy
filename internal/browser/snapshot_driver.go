package browser

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"
)

// CDPCaller addresses the root page with an empty session ID and child pages
// with their flattened CDP session IDs.
type CDPCaller interface {
	Call(ctx context.Context, cdpSessionID string, expectedEpoch uint64, method string, params any, result any) error
}

type FrameSession struct{ SessionID, FrameID string }

// DriverSnapshotSource reads each session in document order. State and
// Capture use the tab owner's current metadata and masked PNG pipeline.
type DriverSnapshotSource struct {
	Driver  CDPCaller
	Frames  []FrameSession
	State   func(context.Context) (SnapshotPage, error)
	Capture func(context.Context, int) ([]byte, error)
}

var _ SnapshotSource = (*DriverSnapshotSource)(nil)

func (s *DriverSnapshotSource) PageState(ctx context.Context) (SnapshotPage, error) {
	return s.State(ctx)
}

func (s *DriverSnapshotSource) Screenshot(ctx context.Context, width int) ([]byte, error) {
	if s.Capture == nil {
		return nil, denied()
	}
	return s.Capture(ctx, width)
}

const (
	cdpTrue = "true"
	// Chromium gives this role to the element that contains a frame.
	roleFrame = "Iframe"
)

type axValue struct{ Value json.RawMessage }

func (v axValue) text() string {
	if len(v.Value) == 0 || string(v.Value) == jsonNull {
		return ""
	}
	var value string
	if err := json.Unmarshal(v.Value, &value); err != nil {
		return string(v.Value)
	}
	return value
}

type axRecord struct {
	NodeID, ParentID, FrameID string
	BackendDOMNodeID          int64
	Ignored                   bool
	Role, Name, Value         axValue
	Properties                []struct {
		Name  string
		Value axValue
	}
}

type snapshotFrameTree struct {
	Frame    struct{ ID string }
	Children []snapshotFrameTree `json:"childFrames"`
}

// snapshotFrame is one document. Only a child document can be missing from a snapshot.
type snapshotFrame struct {
	FrameSession
	child bool
}

// A target can contain several documents. Only out-of-process frames get a
// separate CDP session. Leave those subtrees to their owning session.
func (s *DriverSnapshotSource) snapshotFrames(ctx, children context.Context) ([]snapshotFrame, error) {
	targets := s.Frames
	if len(targets) == 0 {
		targets = []FrameSession{{}}
	}
	attached := make(map[string]bool, len(targets))
	for _, target := range targets {
		if target.FrameID != "" {
			attached[target.FrameID] = true
		}
	}
	var frames []snapshotFrame
	for _, target := range targets {
		remote := target.SessionID != ""
		var reply struct{ FrameTree snapshotFrameTree }
		if err := readFrame(ctx, children, remote, func(work context.Context) error {
			return s.Driver.Call(work, target.SessionID, 0, cdpGetFrameTree, nil, &reply)
		}); err != nil {
			if remote && ctx.Err() == nil {
				continue
			}
			return nil, err
		}
		if target.FrameID == "" {
			target.FrameID = reply.FrameTree.Frame.ID
		}
		frames = append(frames, snapshotFrame{FrameSession: target, child: remote})
		var visit func(snapshotFrameTree)
		visit = func(tree snapshotFrameTree) {
			for _, child := range tree.Children {
				id := child.Frame.ID
				if id == "" || attached[id] {
					continue
				}
				frames = append(frames, snapshotFrame{FrameSession{SessionID: target.SessionID, FrameID: id}, true})
				visit(child)
			}
		}
		visit(reply.FrameTree)
	}
	return frames, nil
}

const (
	snapshotFrameTimeout = 2 * time.Second
	// The stages after the frames need a part of the snapshot time.
	snapshotFrameReserve = 3 * time.Second
)

// readFrame limits the time of a frame in another process. A stalled frame must not end the snapshot.
func readFrame(
	ctx, children context.Context, remote bool, read func(context.Context) error,
) error {
	if !remote {
		return read(ctx)
	}
	work, cancel := context.WithTimeout(children, snapshotFrameTimeout)
	defer cancel()
	return read(work)
}

func snapshotChildren(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, deadline.Add(-snapshotFrameReserve))
}

// documentOrder puts each node before its children. Chromium replies level by
// level, keeps the page order of siblings and can repeat a node without an element.
func documentOrder(nodes []axRecord) []*axRecord {
	known := make(map[string]bool, len(nodes))
	for i := range nodes {
		known[nodes[i].NodeID] = true
	}
	children := make(map[string][]*axRecord)
	var stack []*axRecord
	for i := range nodes {
		n := &nodes[i]
		if known[n.ParentID] {
			children[n.ParentID] = append(children[n.ParentID], n)
		} else {
			stack = append(stack, n)
		}
	}
	slices.Reverse(stack)
	ordered := make([]*axRecord, 0, len(nodes))
	for len(stack) != 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !known[n.NodeID] {
			continue
		}
		delete(known, n.NodeID)
		ordered = append(ordered, n)
		for _, child := range slices.Backward(children[n.NodeID]) {
			stack = append(stack, child)
		}
	}
	return ordered
}

func (s *DriverSnapshotSource) AXTree(ctx context.Context) ([]AXNode, error) {
	children, stop := snapshotChildren(ctx)
	defer stop()
	frames, err := s.snapshotFrames(ctx, children)
	if err != nil {
		return nil, err
	}
	var nodes []AXNode
	read := make(map[string]bool, len(frames))
	for _, frame := range frames {
		var part []AXNode
		err := readFrame(ctx, children, frame.SessionID != "", func(work context.Context) (err error) {
			part, err = s.frameNodes(work, frame.FrameSession)
			return err
		})
		if err != nil {
			// A frame can go away or stop while the snapshot reads the page.
			if frame.child && ctx.Err() == nil {
				continue
			}
			return nil, err
		}
		read[frame.FrameID] = true
		nodes = append(nodes, part...)
	}
	s.markUnread(ctx, children, nodes, read)
	return nodes, nil
}

func (s *DriverSnapshotSource) frameNodes(ctx context.Context, frame FrameSession) ([]AXNode, error) {
	var tree struct{ Nodes []axRecord }
	params := map[string]string{}
	if frame.FrameID != "" {
		params[fieldFrameID] = frame.FrameID
	}
	if err := s.Driver.Call(ctx, frame.SessionID, 0, "Accessibility.getFullAXTree", params, &tree); err != nil {
		return nil, err
	}
	nodes := make([]AXNode, 0, len(tree.Nodes))
	depths := make(map[string]int, len(tree.Nodes))
	for _, raw := range documentOrder(tree.Nodes) {
		depth := depths[raw.ParentID]
		if raw.Ignored {
			depths[raw.NodeID] = depth
			continue
		}
		depths[raw.NodeID] = depth + 1
		n := AXNode{
			CDPSessionID:  frame.SessionID,
			FrameID:       frame.FrameID,
			BackendNodeID: raw.BackendDOMNodeID,
			Role:          raw.Role.text(),
			Name:          raw.Name.text(),
			Value:         raw.Value.text(),
			Depth:         depth,
		}
		if raw.FrameID != "" {
			n.FrameID = raw.FrameID
		}
		for _, p := range raw.Properties {
			switch p.Name {
			case "level":
				if err := json.Unmarshal(p.Value.Value, &n.Level); err != nil {
					return nil, err
				}
			case "protected":
				n.Password = p.Value.text() == cdpTrue
			}
		}
		if n.Role == roleTextbox && n.Value != "" && !n.Password {
			n.Password = s.passwordField(ctx, n.NodeRef)
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

// markUnread finds the frames that the tree shows without their content.
func (s *DriverSnapshotSource) markUnread(ctx, children context.Context, nodes []AXNode, read map[string]bool) {
	for i := range nodes {
		n := &nodes[i]
		if n.Role != roleFrame || n.BackendNodeID == 0 {
			continue
		}
		var result struct {
			Node struct {
				FrameID    string
				Attributes []string
			}
		}
		err := readFrame(ctx, children, n.CDPSessionID != "", func(work context.Context) error {
			return s.Driver.Call(work, n.CDPSessionID, 0, cdpDescribeNode,
				map[string]int64{fieldBackendNodeID: n.BackendNodeID}, &result)
		})
		if err != nil || result.Node.FrameID == "" || read[result.Node.FrameID] {
			continue
		}
		n.Unread = unreadFrame(result.Node.Attributes)
	}
}

// unreadFrame reports only the site of the frame. A full address can contain private data.
func unreadFrame(attributes []string) string {
	for i := 0; i+1 < len(attributes); i += 2 {
		if !strings.EqualFold(attributes[i], "src") {
			continue
		}
		u, err := url.Parse(attributes[i+1])
		if err == nil && u.Host != "" && (u.Scheme == schemeHTTP || u.Scheme == schemeHTTPS) {
			return "frame:" + u.Scheme + "://" + u.Host
		}
	}
	return "frame"
}

// A missing or detached input is treated as protected.
func (s *DriverSnapshotSource) passwordField(ctx context.Context, ref NodeRef) bool {
	if ref.BackendNodeID == 0 {
		return true
	}
	var result struct{ Node struct{ Attributes []string } }
	if err := s.Driver.Call(
		ctx,
		ref.CDPSessionID,
		0,
		cdpDescribeNode,
		map[string]int64{fieldBackendNodeID: ref.BackendNodeID},
		&result,
	); err != nil {
		return true
	}
	attrs := result.Node.Attributes
	for i := 0; i+1 < len(attrs); i += 2 {
		if strings.EqualFold(attrs[i], fieldType) && strings.EqualFold(attrs[i+1], "password") {
			return true
		}
	}
	return false
}
