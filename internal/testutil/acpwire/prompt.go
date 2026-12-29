// Package acpwire lets test agents reproduce provider frames absent from the current ACP schema.
package acpwire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	acpsdk "github.com/coder/acp-go-sdk"
)

const usageKey = "compozy.test/legacyPromptUsage"

// PromptResponse associates the counts with this reply, even when concurrent prompts finish out of order.
func PromptResponse(reason acpsdk.StopReason, usage acpsdk.Usage) (acpsdk.PromptResponse, error) {
	response := acpsdk.PromptResponse{StopReason: reason}
	if err := response.Meta.Set(usageKey, usage); err != nil {
		return acpsdk.PromptResponse{}, fmt.Errorf("encode legacy prompt usage metadata: %w", err)
	}
	return response, nil
}

// WithPromptUsage restores result.usage for fixtures that emulate agents from before token_usage.
// The SDK writes one complete JSON-RPC line per call.
func WithPromptUsage(output io.Writer) io.Writer {
	return promptWriter{output}
}

type promptWriter struct{ output io.Writer }

func (w promptWriter) Write(line []byte) (int, error) {
	if !bytes.Contains(line, []byte(`"`+usageKey+`":`)) {
		return w.output.Write(line)
	}
	var frame struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  struct {
			Meta       acpsdk.Meta       `json:"_meta,omitempty"`
			StopReason acpsdk.StopReason `json:"stopReason"`
			Usage      json.RawMessage   `json:"usage,omitempty"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &frame); err != nil {
		return 0, fmt.Errorf("decode legacy prompt reply: %w", err)
	}
	usage, ok := frame.Result.Meta[usageKey]
	if !ok || frame.Result.StopReason == "" || len(frame.ID) == 0 {
		return w.output.Write(line)
	}
	delete(frame.Result.Meta, usageKey)
	frame.Result.Usage = usage
	encoded, err := json.Marshal(frame)
	if err != nil {
		return 0, fmt.Errorf("encode legacy prompt reply: %w", err)
	}
	encoded = append(encoded, '\n')
	n, err := w.output.Write(encoded)
	if err == nil && n != len(encoded) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return 0, fmt.Errorf("write legacy prompt usage: %w", err)
	}
	return len(line), nil
}
