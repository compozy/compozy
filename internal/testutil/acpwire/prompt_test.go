package acpwire

import (
	"bytes"
	"encoding/json"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
)

func TestPromptUsageFrames(t *testing.T) {
	t.Parallel()

	t.Run("Should pair each legacy report with its reply and keep the other metadata", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		writer := WithPromptUsage(&output)
		first, err := PromptResponse(acpsdk.StopReasonEndTurn, acpsdk.Usage{TotalTokens: 0})
		if err != nil {
			t.Fatal(err)
		}
		second, err := PromptResponse(acpsdk.StopReasonMaxTokens, acpsdk.Usage{TotalTokens: 9007199254740993})
		if err != nil {
			t.Fatal(err)
		}
		if err := second.Meta.Set("source", "fixture"); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			response acpsdk.PromptResponse
			id       string
			total    uint64
			source   string
		}{
			{second, "9007199254740993", 9007199254740993, "fixture"},
			{first, `"first"`, 0, ""},
		} {
			line, err := json.Marshal(
				map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(tc.id), "result": tc.response},
			)
			if err != nil {
				t.Fatal(err)
			}
			line = append(line, '\n')
			output.Reset()
			if n, err := writer.Write(line); err != nil || n != len(line) {
				t.Fatalf("write = %d, %v", n, err)
			}
			var got struct {
				ID     json.RawMessage `json:"id"`
				Result struct {
					Usage *struct {
						Total *uint64 `json:"totalTokens"`
					} `json:"usage"`
					Meta map[string]string `json:"_meta"`
					Stop acpsdk.StopReason `json:"stopReason"`
				} `json:"result"`
			}
			if err := json.Unmarshal(output.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if string(got.ID) != tc.id || got.Result.Stop != tc.response.StopReason ||
				got.Result.Usage == nil || got.Result.Usage.Total == nil || *got.Result.Usage.Total != tc.total ||
				got.Result.Meta["source"] != tc.source || bytes.Contains(output.Bytes(), []byte(usageKey)) ||
				!bytes.HasSuffix(output.Bytes(), []byte("\n")) {
				t.Fatalf("reply = %s", output.Bytes())
			}
		}
	})

	t.Run("Should pass notifications and unmarked replies through unchanged", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		writer := WithPromptUsage(&output)
		for _, line := range []string{
			`{"jsonrpc":"2.0","method":"session/update","params":{"text":"` + usageKey + `"}}`,
			`{"jsonrpc":"2.0","id":1,"result":{"stopReason":"end_turn"}}`,
		} {
			output.Reset()
			if n, err := writer.Write([]byte(line)); err != nil || n != len(line) || output.String() != line {
				t.Fatalf("write = %d, %v, output = %s", n, err, output.String())
			}
		}
	})
}
