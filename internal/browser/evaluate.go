package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const EvaluateLimit = 64 << 10

func tooLarge() error {
	return failure(ErrorCodeResultTooLarge, "The expression and result must each fit in 64 KiB.")
}

func ValidateEvaluateRequest(req EvaluateRequest, tainted bool) error {
	if tainted {
		return failure(ErrorCodeTabTaintedEvaluateDenied, "This browser tab contains a Vault secret.")
	}
	if len(req.Expression) > EvaluateLimit {
		return tooLarge()
	}
	if strings.TrimSpace(req.Expression) == "" || req.TimeoutMS < 0 {
		return failure(ErrorCodeInvalidRequest, "Supply an expression and a valid timeout.")
	}
	return nil
}

type evaluateReply struct {
	Result           struct{ Value json.RawMessage }
	ExceptionDetails *exceptionDetails
}

func (e evaluateReply) awaitSyntaxError() bool {
	if e.ExceptionDetails == nil {
		return false
	}
	ex := e.ExceptionDetails.Exception
	return ex.ClassName == "SyntaxError" && strings.Contains(ex.Description, "await is only valid")
}

// Evaluate runs inside SessionControl.Mutate after transport approval.
// Retry only a parse error. Replaying a runtime exception could repeat effects.
func Evaluate(
	ctx context.Context,
	driver CDPCaller,
	epoch uint64,
	req EvaluateRequest,
	tainted bool,
	values *RedactedValues,
) (json.RawMessage, error) {
	if err := ValidateEvaluateRequest(req, tainted); err != nil {
		return nil, err
	}
	if epoch == 0 {
		return nil, controlLost()
	}
	timeout := 10 * time.Second
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	params := map[string]any{
		fieldExpression:    req.Expression,
		fieldReturnByValue: true,
		fieldAwaitPromise:  req.AwaitPromise,
	}
	var reply evaluateReply
	err := driver.Call(ctx, "", epoch, cdpEvaluate, params, &reply)
	if err == nil && reply.awaitSyntaxError() && ctx.Err() == nil {
		params["replMode"] = true
		params[fieldAwaitPromise] = true
		reply = evaluateReply{}
		err = driver.Call(ctx, "", epoch, cdpEvaluate, params, &reply)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		stop, stopCancel := context.WithTimeout(context.WithoutCancel(ctx), DrainTimeout)
		defer stopCancel()
		stopErr := driver.Call(stop, "", epoch, "Runtime.terminateExecution", nil, nil)
		return nil, &Error{
			Code:    ErrorCodeTimeout,
			Message: "The expression exceeded its deadline.",
			Err:     errors.Join(context.DeadlineExceeded, stopErr),
		}
	}
	if errors.Is(err, cdp.ErrFrameTooLarge) {
		return nil, tooLarge()
	}
	if err != nil {
		return nil, err
	}
	if reply.ExceptionDetails != nil {
		return nil, failure(ErrorCodeInvalidRequest, reply.ExceptionDetails.message(values))
	}
	return ScrubEvaluateResult(reply.Result.Value, values)
}

func ScrubEvaluateResult(raw json.RawMessage, values *RedactedValues) (json.RawMessage, error) {
	if len(raw) > EvaluateLimit {
		return nil, tooLarge()
	}
	if len(raw) == 0 {
		return json.RawMessage(jsonNull), nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	out, err := json.Marshal(scrubJSON(v, values))
	if err != nil {
		return nil, err
	}
	if len(out) > EvaluateLimit {
		return nil, tooLarge()
	}
	return out, nil
}

func scrubJSON(value any, values *RedactedValues) any {
	switch v := value.(type) {
	case string:
		return values.Scrub(v)
	case []any:
		for i, item := range v {
			v[i] = scrubJSON(item, values)
		}
	case map[string]any:
		clean := make(map[string]any, len(v))
		for key, item := range v {
			if sensitive.MatchString(key + "=value") {
				item = redacted
			}
			clean[values.Scrub(key)] = scrubJSON(item, values)
		}
		return clean
	}
	return value
}
