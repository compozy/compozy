package browser

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

type loginDocument struct {
	ID     string `json:"id"`
	Loader string `json:"loaderId"`
	Origin string `json:"securityOrigin"`
}

type loginFrameTree struct {
	Frame    loginDocument    `json:"frame"`
	Children []loginFrameTree `json:"childFrames"`
}

func (tree loginFrameTree) find(id string) loginDocument {
	if id == "" || tree.Frame.ID == id {
		return tree.Frame
	}
	for _, child := range tree.Children {
		if f := child.find(id); f.ID != "" {
			return f
		}
	}
	return loginDocument{}
}

type loginDocuments struct {
	mu     sync.Mutex
	frames map[string]loginGeneration
}

type loginGeneration struct {
	loader     string
	generation uint64
}

// Mirror the desktop relay's generation counter for each committed loader.
func (d *loginDocuments) record(f loginDocument) uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.frames == nil {
		d.frames = make(map[string]loginGeneration)
	}
	prev := d.frames[f.ID]
	if prev.loader != f.Loader {
		prev = loginGeneration{f.Loader, prev.generation + 1}
		d.frames[f.ID] = prev
	}
	return prev.generation
}

func (t *liveTab) loginEvent(e CDPEvent) {
	if e.Method != cdpPageFrameNavigated {
		return
	}
	var event struct{ Frame loginDocument }
	if json.Unmarshal(e.Params, &event) == nil && event.Frame.ID != "" && event.Frame.Loader != "" {
		t.loginDocs.record(event.Frame)
	}
}

func (t *liveTab) loginDocument(ctx context.Context, session, frame string) (loginDocument, error) {
	var reply struct{ FrameTree loginFrameTree }
	if err := t.driver.Call(ctx, session, 0, "Page.getFrameTree", nil, &reply); err != nil {
		return loginDocument{}, err
	}
	f := reply.FrameTree.find(frame)
	if f.ID == "" || f.Loader == "" || !exactVaultOrigin(f.Origin) {
		return loginDocument{}, originMismatch()
	}
	return f, nil
}

func (t *liveTab) fillSecret(ctx context.Context, a Actor, epoch uint64, r ActRequest) error {
	if err := t.checkSecret(ctx, a, r); err != nil {
		return err
	}
	v := t.vault
	n, err := t.resolve(ctx, a, r.Ref, r.Selector)
	if err != nil {
		return err
	}
	if _, _, err = t.point(ctx, n, epoch); err != nil {
		return err
	}
	f, err := t.loginDocument(ctx, n.CDPSessionID, n.FrameID)
	if err != nil {
		return originMismatch()
	}
	if err := v.Policy.authorize(ctx, a, r.SecretRef, f.Origin); err != nil {
		return err
	}
	target := VaultTarget{
		TabID:     t.id,
		SessionID: n.CDPSessionID,
		Epoch:     epoch,
		Binding:   FocusedReceiverBinding{FrameID: f.ID, Origin: f.Origin, BackendNodeID: n.BackendNodeID},
	}
	receiver := loginReceiver{PageDriver: t.driver, tab: t, document: f}
	if err = t.driver.Call(
		ctx,
		n.CDPSessionID,
		epoch,
		"DOM.focus",
		map[string]int64{fieldBackendNodeID: n.BackendNodeID},
		nil,
	); err != nil {
		return originMismatch()
	}
	binding, err := receiver.inspect(ctx, target)
	if err != nil || binding.BackendNodeID != n.BackendNodeID || binding.Origin != f.Origin || binding.FrameID != f.ID {
		return originMismatch()
	}
	target.Binding = binding
	return v.Fill(ctx, a, r, target, receiver)
}

type loginReceiver struct {
	PageDriver
	tab      *liveTab
	document loginDocument
}

func (r loginReceiver) FocusAndInspect(ctx context.Context, target VaultTarget) (FocusedReceiverBinding, error) {
	// Focus already belongs to the requested node. Never move it back after a redirect.
	for _, event := range []string{cdpRawKeyDown, cdpKeyUp} {
		params := map[string]any{fieldType: event}
		if event == cdpRawKeyDown {
			params["commands"] = []string{"selectAll"}
		}
		if err := r.Call(ctx, target.SessionID, target.Epoch, "Input.dispatchKeyEvent", params, nil); err != nil {
			return FocusedReceiverBinding{}, err
		}
	}
	return r.inspect(ctx, target)
}

func (r loginReceiver) inspect(ctx context.Context, target VaultTarget) (FocusedReceiverBinding, error) {
	var b FocusedReceiverBinding
	var err error
	if head, ok := r.PageDriver.(*headlessPage); ok {
		actual, inspectErr := head.FocusedReceiver(ctx, target.SessionID, target.Epoch, target.Binding.FrameID)
		b, err = FocusedReceiverBinding(actual), inspectErr
	} else {
		b, err = r.inspectDesktop(ctx, target)
	}
	if err != nil {
		return b, err
	}
	current, err := r.tab.loginDocument(ctx, target.SessionID, target.Binding.FrameID)
	if err != nil || current != r.document {
		return b, originMismatch()
	}
	return b, nil
}

const loginFocusedNode = `(() => {
 if (!document.hasFocus()) return null;
 let node = document.activeElement;
 while (node?.shadowRoot?.activeElement) node = node.shadowRoot.activeElement;
 return node;
})()`

func (r loginReceiver) inspectDesktop(ctx context.Context, target VaultTarget) (b FocusedReceiverBinding, err error) {
	var world struct{ ExecutionContextID int64 }
	session := target.SessionID
	params := map[string]string{"frameId": r.document.ID, "worldName": "compozy-focus"}
	if err = r.Call(
		ctx,
		session,
		0,
		"Page.createIsolatedWorld",
		params,
		&world,
	); err != nil ||
		world.ExecutionContextID <= 0 {
		return b, originMismatch()
	}
	var active struct{ Result struct{ ObjectID string } }
	eval := map[string]any{"contextId": world.ExecutionContextID, fieldExpression: loginFocusedNode, fieldSilent: true}
	if err = r.Call(
		ctx,
		session,
		target.Epoch,
		"Runtime.evaluate",
		eval,
		&active,
	); err != nil ||
		active.Result.ObjectID == "" {
		return b, originMismatch()
	}
	ref := map[string]string{fieldObjectID: active.Result.ObjectID}
	defer func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(err, r.Call(clean, session, 0, "Runtime.releaseObject", ref, nil))
	}()
	var desc struct{ Node struct{ BackendNodeID int64 } }
	if err := r.Call(ctx, session, 0, "DOM.describeNode", ref, &desc); err != nil {
		return b, err
	}
	return FocusedReceiverBinding{
		FrameID:       r.document.ID,
		Origin:        r.document.Origin,
		DocumentGen:   r.tab.loginDocs.record(r.document),
		BackendNodeID: desc.Node.BackendNodeID,
	}, nil
}

func (t *liveTab) checkSecret(ctx context.Context, a Actor, r ActRequest) error {
	v := t.vault
	if v == nil || v.Reader == nil || v.Policy.Store == nil || a.Kind == ActorApp || !browserSecretRef(r.SecretRef) {
		return denied()
	}
	p, exists, err := v.Policy.Store.BrowserPolicy(ctx, a.ProfileID, a.WorkspaceID, r.SecretRef)
	if err != nil {
		return err
	}
	if !exists {
		return failure(ErrorCodeVaultSecretNotFound, "The browser secret does not exist.")
	}
	if p.ProfileID != a.ProfileID || p.WorkspaceID != a.WorkspaceID || p.Ref != r.SecretRef ||
		len(p.AllowedOrigins) == 0 {
		return originMismatch()
	}
	return nil
}
