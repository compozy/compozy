package cli

import (
	"encoding/json"
	"errors"
	"io"
)

const responseBodyDrainLimit int64 = 64 << 10

func drainResponseBody(method string, path string, body io.Reader) error {
	if err := discardResponseBodyBounded(body); err != nil {
		return wrapCLIError("cli: drain %s %s response", err, method, path)
	}
	return nil
}

func decodeJSONResponseBody(method string, path string, body io.Reader, target any) error {
	decoder := json.NewDecoder(body)
	decodeErr := decoder.Decode(target)
	drainErr := drainResponseBody(method, path, io.MultiReader(decoder.Buffered(), body))
	if decodeErr != nil {
		decodeErr = wrapCLIError("cli: decode %s %s response", decodeErr, method, path)
	}
	return errors.Join(decodeErr, drainErr)
}

func discardResponseBodyBounded(body io.Reader) error {
	if body == nil {
		return nil
	}
	_, err := io.Copy(io.Discard, io.LimitReader(body, responseBodyDrainLimit))
	return err
}
