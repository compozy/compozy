package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/gin-gonic/gin"
)

func decodeStrictLoopJSONBody(c *gin.Context, target any) error {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return io.EOF
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return fmt.Errorf("read loop request body: %w", err)
	}
	if path, found := looppkg.RetiredRuntimeKeyPath(body); found {
		return fmt.Errorf(
			"retired runtime key %s; see "+dsl.RuntimeSelectionDocsURL,
			path,
		)
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err := decodeStrictJSONBody(c, target); err != nil {
		return err
	}
	if patch, ok := target.(*contract.PutLoopConfigRequest); ok {
		return recordClearedLoopOverrides(body, patch)
	}
	return nil
}

// Null clears an override. Keep this distinction at the HTTP boundary so the SDK
// generator can continue to expose a typed configuration request.
func recordClearedLoopOverrides(body []byte, patch *contract.PutLoopConfigRequest) error {
	var fields struct {
		Config map[string]json.RawMessage `json:"config"`
	}
	if err := json.Unmarshal(body, &fields); err != nil {
		return err
	}
	for key, raw := range fields.Config {
		if !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			continue
		}
		if patch.Cleared == nil {
			patch.Cleared = make(map[string]bool)
		}
		patch.Cleared[strings.ToLower(key)] = true
	}
	if patch.Cleared["enabled_checks_json"] {
		patch.Config.EnabledChecks = nil
	}
	return nil
}
