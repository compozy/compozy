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
	if r.Action == actionDialog && r.Dialog != nil {
		return t.answerDialog(ctx, a, epoch, DialogAnswer{DialogResponse: *r.Dialog})
	}
	if r.Action != actionUpload || t.media.cfg.UploadRoots == nil ||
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
		defer t.consumeChooser(c)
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

func (t *liveTab) consumeChooser(c *mediaChooser) bool {
	t.mu.Lock()
	if t.media.chooser != c {
		t.mu.Unlock()
		return false
	}
	wasWaiting := t.waitingForInputLocked()
	t.clearChooserLocked()
	t.unlockAndNotifyInputWait(wasWaiting)
	return true
}

// Upload consumes one bounded multipart stream under the same control fence as act.
func (m *Manager) Upload(
	ctx context.Context,
	a Actor,
	id, chooser string,
	next func() (UploadFile, error),
) (ActResult, error) {
	return m.UploadForDocument(ctx, a, id, chooser, 0, next)
}

func (m *Manager) UploadForDocument(
	ctx context.Context,
	a Actor,
	id, chooser string,
	generation uint64,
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
		if generation != 0 && (c == nil || c.info.DocumentGen != generation || c.info.ChooserID != chooser) {
			return staleRef()
		}
		if c == nil || chooser == "" || c.info.ChooserID != chooser {
			return noMediaChooser()
		}
		if err := t.sendUpload(ctx, c, epoch, next); err != nil {
			return err
		}
		info := t.snapshot()
		result = ActResult{
			TabID:   id,
			Epoch:   epoch,
			Action:  actionUpload,
			Outcome: journalOK,
			OK:      true,
			URL:     info.URL,
			Title:   info.Title,
		}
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
 if (!this.transfer.files.length) {
   input.dispatchEvent(new Event("cancel",{bubbles:true}));
   return;
 }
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
	if err := call(
		"Page.createIsolatedWorld",
		map[string]string{fieldFrameID: c.node.FrameID, "worldName": "compozy-upload"},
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
				map[string]string{fieldObjectGroup: group},
				nil,
			),
		)
	}()
	var input struct{ Object struct{ ObjectID string } }
	if err := call(
		cdpResolveNode,
		map[string]any{
			fieldBackendNodeID:   c.node.BackendNodeID,
			"executionContextId": world.ExecutionContextID,
			fieldObjectGroup:     group,
		},
		&input,
	); err != nil {
		return err
	}
	upload := uploadObject{object: input.Object.ObjectID, group: group, call: call}
	invoke := upload.invoke
	if err := invoke(makeUpload); err != nil {
		return err
	}
	if err := streamUploadFiles(ctx, c.info.Multiple, next, invoke); err != nil {
		return err
	}
	if !t.consumeChooser(c) {
		return noMediaChooser()
	}
	return t.commitUpload(ctx, c, world.ExecutionContextID, upload)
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
			// The chooser sends no files on Cancel. Commit it under the same control fence.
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
		if err := streamUploadContent(ctx, file, buf, &total, invoke); err != nil {
			return err
		}
		mediaType, _, _ := strings.Cut(mime.TypeByExtension(filepath.Ext(file.Name)), ";")
		if err := invoke(finishUploadFile, file.Name, mediaType); err != nil {
			return err
		}
	}
}

type uploadObject struct {
	object, group string
	call          func(string, any, any) error
}

func (u *uploadObject) invoke(fn string, values ...string) error {
	if u.object == "" {
		return noMediaChooser()
	}
	args := make([]map[string]string, len(values))
	for i, v := range values {
		args[i] = map[string]string{fieldValue: v}
	}
	var reply struct {
		ExceptionDetails *struct{}
		Result           struct{ ObjectID string }
	}
	if err := u.call(
		cdpCallFunctionOn,
		map[string]any{
			fieldObjectID:            u.object,
			fieldFunctionDeclaration: fn,
			fieldArguments:           args,
			fieldObjectGroup:         u.group,
		},
		&reply,
	); err != nil {
		return err
	}
	if reply.ExceptionDetails != nil {
		return noMediaChooser()
	}
	if fn == makeUpload {
		u.object = reply.Result.ObjectID
	}
	return nil
}

func (t *liveTab) commitUpload(ctx context.Context, c *mediaChooser, worldID int64, upload uploadObject) error {
	// Runtime.evaluate participates in the driver takeover fence.
	if err := upload.invoke("function(){globalThis.pendingUpload=this}"); err != nil {
		return err
	}
	var result struct{ ExceptionDetails *struct{} }
	expression := "(()=>{const staged=globalThis.pendingUpload;delete globalThis.pendingUpload;(" +
		commitUpload + ").call(staged)})()"
	if err := upload.call(
		cdpEvaluate,
		map[string]any{fieldExpression: expression, fieldContextID: worldID},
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
				cdpCallFunctionOn,
				map[string]string{
					fieldObjectID:            upload.object,
					fieldFunctionDeclaration: "function(){if(globalThis.pendingUpload===this) delete globalThis.pendingUpload}",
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

func streamUploadContent(
	ctx context.Context,
	file UploadFile,
	buf []byte,
	total *int64,
	invoke func(string, ...string) error,
) error {
	var size int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := file.Content.Read(buf)
		size += int64(n)
		*total += int64(n)
		if size > MaxUploadBytes || *total > MaxUploadTotal {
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
	return nil
}
