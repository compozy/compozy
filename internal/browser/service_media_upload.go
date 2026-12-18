package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"path/filepath"
	"strings"
	"time"
)

func noMediaChooser() error { return failure(ErrorCodeNoFileChooser, "Select a live file chooser.") }

func (t *liveTab) actMedia(ctx context.Context, a Actor, epoch uint64, r ActRequest) error {
	if r.Action == "dialog" && r.Dialog != nil {
		return t.answerDialog(ctx, a, epoch, DialogAnswer{DialogResponse: *r.Dialog})
	}
	if r.Action != "upload" || t.media.cfg.UploadRoots == nil ||
		(a.Kind != ActorAgent && (a.Kind != ActorHuman || !a.IsOperator)) {
		return denied()
	}
	t.mu.Lock()
	c := t.media.chooser
	t.mu.Unlock()
	if c == nil {
		return noMediaChooser()
	}
	id := r.ChooserID
	if id == "" {
		node, err := t.resolve(ctx, a, r.Ref, r.Selector)
		if err != nil {
			return err
		}
		if node.BackendNodeID != c.node.BackendNodeID || node.CDPSessionID != c.node.CDPSessionID {
			return noMediaChooser()
		}
		id = c.info.ChooserID
	}
	roots, err := t.media.cfg.UploadRoots(ctx, a)
	if err != nil {
		return err
	}
	return c.files.WithFiles(ctx, id, roots, r.Paths, func(ctx context.Context, files []UploadFile) error {
		defer func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.media.chooser == c {
				t.clearChooserLocked()
			}
		}()
		return t.sendUpload(ctx, c, epoch, func() (UploadFile, error) {
			if len(files) == 0 {
				return UploadFile{}, io.EOF
			}
			f := files[0]
			files = files[1:]
			return f, nil
		})
	})
}

// Upload consumes one bounded multipart stream under the same control fence as act.
func (m *Manager) Upload(
	ctx context.Context,
	a Actor,
	id, chooser string,
	next func() (UploadFile, error),
) (ActResult, error) {
	var result ActResult
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	err = t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		t.mu.Lock()
		c := t.media.chooser
		t.mu.Unlock()
		if c == nil || chooser == "" || c.info.ChooserID != chooser {
			return noMediaChooser()
		}
		if err := t.sendUpload(ctx, c, epoch, next); err != nil {
			return err
		}
		info := t.snapshot()
		result = ActResult{TabID: id, Epoch: epoch, Action: "upload", OK: true, URL: info.URL, Title: info.Title}
		return nil
	})
	return result, driverError(err)
}

// Retain chunks in an isolated world until all files pass the limits.
const makeUpload = `function(){
 if (!this.isConnected || this.type !== "file") return null;
 return {input:this, transfer:new DataTransfer(), parts:[]};
}`
const appendUpload = `function(data){
 const raw=atob(data), chunk=new Uint8Array(raw.length);
 for(let i=0;i<raw.length;i++) chunk[i]=raw.charCodeAt(i);
 this.parts.push(chunk);
}`
const finishUploadFile = `function(name,type){
 this.transfer.items.add(new File(this.parts,name,{type}));
 this.parts=[];
}`
const commitUpload = `function(){
 const input=this.input;
 if (!input.isConnected || input.type !== "file" || (!input.multiple && this.transfer.files.length>1)) throw Error();
 input.files=this.transfer.files;
 for (const type of ["input","change"]) input.dispatchEvent(new Event(type,{bubbles:true}));
}`

func (t *liveTab) sendUpload(
	ctx context.Context,
	c *mediaChooser,
	epoch uint64,
	next func() (UploadFile, error),
) (err error) {
	call := func(method string, p, out any) error {
		return t.driver.Call(ctx, c.node.CDPSessionID, epoch, method, p, out)
	}
	var world struct{ ExecutionContextID int64 }
	if err = call(
		"Page.createIsolatedWorld",
		map[string]string{"frameId": c.node.FrameID, "worldName": "compozy-upload"},
		&world,
	); err != nil {
		return err
	}
	if world.ExecutionContextID == 0 {
		return noMediaChooser()
	}
	group := "upload-" + c.info.ChooserID
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(
			err,
			t.driver.Call(
				cleanup,
				c.node.CDPSessionID,
				0,
				"Runtime.releaseObjectGroup",
				map[string]string{"objectGroup": group},
				nil,
			),
		)
	}()
	var input struct{ Object struct{ ObjectID string } }
	if err = call(
		"DOM.resolveNode",
		map[string]any{
			"backendNodeId":      c.node.BackendNodeID,
			"executionContextId": world.ExecutionContextID,
			"objectGroup":        group,
		},
		&input,
	); err != nil {
		return err
	}
	object := input.Object.ObjectID
	invoke := func(fn string, values ...string) error {
		if object == "" {
			return noMediaChooser()
		}
		args := make([]map[string]string, len(values))
		for i, v := range values {
			args[i] = map[string]string{"value": v}
		}
		var reply struct {
			ExceptionDetails *struct{}
			Result           struct{ ObjectID string }
		}
		if err := call(
			"Runtime.callFunctionOn",
			map[string]any{"objectId": object, "functionDeclaration": fn, "arguments": args, "objectGroup": group},
			&reply,
		); err != nil {
			return err
		}
		if reply.ExceptionDetails != nil {
			return noMediaChooser()
		}
		if fn == makeUpload {
			object = reply.Result.ObjectID
		}
		return nil
	}
	if err := invoke(makeUpload); err != nil {
		return err
	}
	if err := streamUploadFiles(ctx, c.info.Multiple, next, invoke); err != nil {
		return err
	}
	t.mu.Lock()
	live := t.media.chooser == c
	if live {
		t.clearChooserLocked()
	}
	t.mu.Unlock()
	if !live {
		return noMediaChooser()
	}
	// Runtime.evaluate participates in the driver takeover fence.
	if err := invoke("function(){globalThis.pendingUpload=this}"); err != nil {
		return err
	}
	var result struct{ ExceptionDetails *struct{} }
	expression := "(()=>{const staged=globalThis.pendingUpload;delete globalThis.pendingUpload;(" + commitUpload + ").call(staged)})()"
	if err := call(
		"Runtime.evaluate",
		map[string]any{"expression": expression, "contextId": world.ExecutionContextID},
		&result,
	); err != nil {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		return errors.Join(
			err,
			t.driver.Call(
				clean,
				c.node.CDPSessionID,
				0,
				"Runtime.callFunctionOn",
				map[string]string{
					"objectId":            object,
					"functionDeclaration": "function(){if(globalThis.pendingUpload===this) delete globalThis.pendingUpload}",
				},
				nil,
			),
		)
	}
	if result.ExceptionDetails != nil {
		return noMediaChooser()
	}
	return nil
}

func streamUploadFiles(
	ctx context.Context,
	multiple bool,
	next func() (UploadFile, error),
	invoke func(string, ...string) error,
) error {
	buf := make([]byte, 256<<10)
	var total int64
	for count := 0; ; count++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		file, err := next()
		if err == io.EOF {
			if count == 0 {
				return invalidAction()
			}
			return nil
		}
		if err != nil {
			return err
		}
		if count >= MaxUploadFiles || count > 0 && !multiple || file.Size > MaxUploadBytes {
			return uploadLimit()
		}
		if file.Content == nil || file.Name == "" || strings.ContainsAny(file.Name, "/\\\x00\r\n") {
			return invalidAction()
		}
		var size int64
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, readErr := file.Content.Read(buf)
			size += int64(n)
			total += int64(n)
			if size > MaxUploadBytes || total > MaxUploadTotal {
				return uploadLimit()
			}
			if n > 0 {
				if err := invoke(appendUpload, base64.StdEncoding.EncodeToString(buf[:n])); err != nil {
					return err
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return readErr
			}
			if n == 0 {
				return io.ErrNoProgress
			}
		}
		if file.Size >= 0 && size != file.Size {
			return io.ErrUnexpectedEOF
		}
		mediaType, _, _ := strings.Cut(mime.TypeByExtension(filepath.Ext(file.Name)), ";")
		if err := invoke(finishUploadFile, file.Name, mediaType); err != nil {
			return err
		}
	}
}
