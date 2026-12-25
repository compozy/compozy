package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/gin-gonic/gin"
)

const unknownJSONFieldPrefix = "json: unknown field "

// ErrUnknownJSONField identifies request fields that are absent from the public contract.
var ErrUnknownJSONField = errors.New("unknown_field")

func normalizeStrictJSONDecodeError(err error) error {
	if err == nil {
		return nil
	}
	rawField, found := strings.CutPrefix(err.Error(), unknownJSONFieldPrefix)
	if !found {
		return err
	}
	field, unquoteErr := strconv.Unquote(strings.TrimSpace(rawField))
	if unquoteErr != nil {
		return fmt.Errorf("%w: %s: %v", ErrUnknownJSONField, strings.TrimSpace(rawField), unquoteErr)
	}
	return fmt.Errorf("%w: %s", ErrUnknownJSONField, field)
}

// Keep the public rule type usable by generated clients. Translate malformed scalar values at the request boundary.
func decodeRequiredReadBody(c *gin.Context, target any) error {
	err := decodeStrictJSONBody(c, target)
	if bad, ok := errors.AsType[*json.UnmarshalTypeError](err); ok &&
		(bad.Field == "required_reads" || strings.HasPrefix(bad.Field, "required_reads.") || bad.Field == "expected_args") {
		return automationpkg.ErrInvalidRequiredRead
	}
	return err
}
