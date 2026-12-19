package headless

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/chromedp/cdproto/input"
)

var ErrReceiverChanged = errors.New("browser_secret_origin_mismatch")

type FocusedReceiverBinding struct {
	FrameID, Origin string
	BackendNodeID   int64
	DocumentGen     uint64
}

type frame struct {
	ID     string `json:"id"`
	Loader string `json:"loaderId"`
	Origin string `json:"securityOrigin"`
}

type frameTree struct {
	Frame    frame       `json:"frame"`
	Children []frameTree `json:"childFrames"`
}

func (t frameTree) find(id string) frame {
	if t.Frame.ID == id {
		return t.Frame
	}
	for _, child := range t.Children {
		if found := child.find(id); found.ID != "" {
			return found
		}
	}
	return frame{}
}

type document struct {
	frame
	generation uint64
}

// Both the event stream and an explicit frame read can observe the same commit.
func (d *Driver) record(f frame) document {
	old := d.documents[f.ID]
	if old.generation == 0 || old.frame != f {
		old = document{f, old.generation + 1}
		d.documents[f.ID] = old
	}
	return old
}

func (d *Driver) committed(ctx context.Context, session, frameID string) (document, error) {
	var tree struct {
		Tree frameTree `json:"frameTree"`
	}
	if err := d.control.Call(ctx, session, 0, "Page.getFrameTree", nil, &tree); err != nil {
		return document{}, err
	}
	f := tree.Tree.find(frameID)
	if f.ID == "" || f.Loader == "" || f.Origin == "" || f.Origin == "null" || f.Origin == "://" {
		return document{}, ErrReceiverChanged
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.record(f), nil
}

// Inspect the receiving frame in a separate world. Page scripts can replace DOM getters in the main world.
const focusExpression = `(() => {
 if (!document.hasFocus()) return null;
 let node = document.activeElement;
 while (node?.shadowRoot?.activeElement) node = node.shadowRoot.activeElement;
 return node;
})()`

func (d *Driver) inspect(
	ctx context.Context,
	id string,
	epoch uint64,
	frameID string,
	deliver func(string, FocusedReceiverBinding) error,
) (_ FocusedReceiverBinding, err error) {
	var binding FocusedReceiverBinding
	session, err := d.session(id)
	if err != nil {
		return binding, err
	}
	doc, err := d.committed(ctx, session, frameID)
	if err != nil {
		return binding, err
	}
	var world struct {
		ID int64 `json:"executionContextId"`
	}
	params := map[string]string{"frameId": frameID, "worldName": "compozy-focus"}
	if err := d.control.Call(ctx, session, 0, "Page.createIsolatedWorld", params, &world); err != nil {
		return binding, err
	}
	if world.ID == 0 {
		return binding, ErrReceiverChanged
	}
	var active struct {
		Result struct {
			ID string `json:"objectId"`
		} `json:"result"`
	}
	eval := map[string]any{"expression": focusExpression, "contextId": world.ID, "silent": true}
	if err := d.control.Call(ctx, session, epoch, "Runtime.evaluate", eval, &active); err != nil {
		return binding, err
	}
	if active.Result.ID == "" {
		return binding, ErrReceiverChanged
	}
	ref := map[string]string{"objectId": active.Result.ID}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(err, d.control.Call(cleanup, session, 0, "Runtime.releaseObject", ref, nil))
	}()
	var desc struct {
		Node struct {
			ID int64 `json:"backendNodeId"`
		} `json:"node"`
	}
	if err := d.control.Call(ctx, session, 0, "DOM.describeNode", ref, &desc); err != nil {
		return binding, err
	}
	if desc.Node.ID <= 0 {
		return binding, ErrReceiverChanged
	}
	binding = FocusedReceiverBinding{frameID, doc.Origin, desc.Node.ID, doc.generation}
	if deliver != nil {
		return binding, deliver(session, binding)
	}
	return binding, nil
}

// FocusedReceiver captures the binding before the caller authorizes and decrypts a value.
func (d *Driver) FocusedReceiver(
	ctx context.Context,
	id string,
	epoch uint64,
	frameID string,
) (FocusedReceiverBinding, error) {
	d.input.Lock()
	defer d.input.Unlock()
	return d.inspect(ctx, id, epoch, frameID, nil)
}

func (d *Driver) FillFocusedIfMatched(
	ctx context.Context,
	id string,
	epoch uint64,
	binding FocusedReceiverBinding,
	plaintext string,
) error {
	d.input.Lock()
	defer d.input.Unlock()
	if epoch == 0 || binding.FrameID == "" || binding.DocumentGen == 0 || binding.BackendNodeID <= 0 ||
		binding.Origin == "" {
		return ErrReceiverChanged
	}
	_, err := d.inspect(ctx, id, epoch, binding.FrameID, func(session string, current FocusedReceiverBinding) error {
		if current != binding {
			return ErrReceiverChanged
		}
		d.mu.Lock()
		doc := d.documents[binding.FrameID]
		d.mu.Unlock()
		if doc.generation != binding.DocumentGen || doc.Origin != binding.Origin {
			return ErrReceiverChanged
		}
		return d.control.Call(
			ctx,
			session,
			epoch,
			input.CommandInsertText,
			input.InsertTextParams{Text: plaintext},
			nil,
		)
	})
	return err
}

func changesFocus(method string) bool {
	return strings.HasPrefix(method, "Input.") || method == "Page.navigate" || method == "Runtime.evaluate" ||
		method == "DOM.focus" ||
		method == "DOM.setFileInputFiles"
}
