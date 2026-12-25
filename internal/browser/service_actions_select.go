package browser

import (
	"context"
	"encoding/json"
	"errors"
)

func (t *liveTab) selectValues(ctx context.Context, n NodeRef, epoch uint64, values []string) (err error) {
	var object struct{ Object struct{ ObjectID string } }
	call := func(method string, p, out any) error {
		return t.driver.Call(ctx, n.CDPSessionID, epoch, method, p, out)
	}
	if err := call(cdpResolveNode, map[string]int64{fieldBackendNodeID: n.BackendNodeID}, &object); err != nil {
		return err
	}
	id := object.Object.ObjectID
	if id == "" {
		return staleRef()
	}
	defer func() {
		err = errors.Join(err, call(cdpReleaseObject, map[string]string{fieldObjectID: id}, nil))
	}()
	var result struct{ ExceptionDetails json.RawMessage }
	args := map[string]any{
		fieldObjectID: id,
		fieldFunctionDeclaration: "function(values){" +
			"for(const o of this.options)o.selected=values.includes(o.value);" +
			"for(const name of ['input','change'])this.dispatchEvent(new Event(name,{bubbles:true}))}",
		fieldArguments: []map[string]any{{fieldValue: values}},
	}
	if err := call(cdpCallFunctionOn, args, &result); err != nil {
		return err
	}
	if len(result.ExceptionDetails) > 0 {
		return invalidAction()
	}
	return nil
}
