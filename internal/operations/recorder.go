// Package operations tracks external effects across tool calls and restarts.
package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"
)

type State string

const (
	Prepared  State = "prepared"
	Sent      State = "sent"
	Confirmed State = "confirmed"
	Failed    State = "failed"
	Uncertain State = "uncertain"
	Resolved  State = "resolved"
)

var (
	ErrUncertain  = errors.New("operation_uncertain")
	ErrTransition = errors.New("invalid operation transition")
	ErrConfirmed  = errors.New("an earlier call confirmed this operation")
)

type Operation struct {
	// The source session supplies the workspace for scoped reads.
	WorkspaceID                                                         string
	ID, SessionID, InstanceID, ToolID, Account, Server, Target, Content string
	EffectDigest, RequestKey, ApprovalID, RepeatKey, ReadTool           string
	State                                                               State
	Receipt                                                             json.RawMessage
	CreatedAt, SentAt, FinishedAt                                       time.Time
	VerifiedBy                                                          []string
	PreviousApprovals                                                   []string
	Resolution                                                          *Resolution
	KeyPath                                                             string
	RepeatUpdate                                                        bool
}

type Receipt struct {
	BeforeSend bool
	State      State
	Result     json.RawMessage
}

type Recorder interface {
	Active(context.Context, string) (Operation, error)
	Prepare(context.Context, Operation) (Operation, error)
	MarkSent(context.Context, string) error
	Reclaim(context.Context, Operation) error
	Finish(context.Context, string, Receipt) error
	Get(context.Context, string) (Operation, error)
	Recover(context.Context) ([]Operation, error)
	Resolve(context.Context, string, Proof) error
	RecordRead(context.Context, Read) error
}

func EffectDigest(instanceID, toolID, server, account string, input json.RawMessage) (string, error) {
	canonical, err := jsontext.AppendFormat(nil, input, jsontext.ReorderRawObjects(true))
	if err != nil {
		return "", fmt.Errorf("invalid operation input: %w", err)
	}
	b, err := json.Marshal([]string{instanceID, toolID, server, account, string(canonical)})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// RepeatableUpdate limits a server hint to verbs that replace existing data.
func RepeatableUpdate(tool string, hint bool) bool {
	if !hint {
		return false
	}
	if i := strings.LastIndex(tool, "__"); i >= 0 {
		tool = tool[i+2:]
	}
	update := false
	isSeparator := func(r rune) bool { return r == '-' || r == '_' || r == '.' }
	for word := range strings.FieldsFuncSeq(strings.ToLower(tool), isSeparator) {
		switch word {
		case "send",
			"reply",
			"post",
			"publish",
			"create",
			"invite",
			"share",
			"upload",
			"append",
			"forward",
			"dispatch",
			"charge",
			"pay":
			return false
		case "update", "edit", "replace", "set", "patch":
			update = true
		}
	}
	return update
}

func (op Operation) CanRepeat(previous Operation) bool {
	if previous.State != Uncertain || previous.EffectDigest != op.EffectDigest {
		return false
	}
	if previous.KeyPath != "" {
		return previous.KeyPath == op.KeyPath && previous.RepeatKey != ""
	}
	return op.KeyPath == "" && previous.RepeatUpdate && op.RepeatUpdate
}
