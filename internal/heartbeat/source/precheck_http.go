package source

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"
)

type responseState struct {
	Digest   string `json:"digest"`
	ETag     string `json:"etag,omitempty"`
	Modified string `json:"last_modified,omitempty"`
}

func (r *PrecheckReader) readHTTP(ctx context.Context, req Request, p httpParams) (Result, error) {
	if r.Get == nil {
		return Result{}, Failure(precheckUnavailable, "the HTTP reader is unavailable")
	}
	var last responseState
	if err := readState(req.State, &last); err != nil {
		return Result{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL, nil)
	if err != nil {
		return Result{}, Failure(precheckInvalidParams, "invalid precheck URL")
	}
	if last.ETag != "" {
		request.Header.Set("If-None-Match", last.ETag)
	} else if last.Modified != "" {
		request.Header.Set("If-Modified-Since", last.Modified)
	}
	response, err := r.Get(request, p.VaultRef)
	if err != nil {
		return Result{}, err
	}
	body, err := responseBody(response.Body, req.Limits.MaxOutputBytes)
	if err != nil {
		return Result{}, err
	}
	// A URL query can contain credentials. Only show the configured origin and path.
	checked := SanitizeText(request.URL.Scheme+"://"+request.URL.Host+request.URL.EscapedPath(), 512) +
		" (" + strconv.Itoa(response.StatusCode) + ")"
	if response.StatusCode == http.StatusNotModified && last.Digest != "" && (last.ETag != "" || last.Modified != "") {
		return Result{Items: []Item{}, State: req.State, Checked: checked}, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || response.StatusCode == http.StatusPartialContent {
		return Result{}, Failure("source_http_failed", "HTTP status "+strconv.Itoa(response.StatusCode))
	}
	if p.Pointer != "" {
		body, err = selectJSON(body, p.Pointer)
		if err != nil {
			return Result{}, err
		}
	}
	next := responseState{ETag: response.Header.Get("ETag"), Modified: response.Header.Get("Last-Modified")}
	result, err := responseResult("HTTP response", body, last, next)
	result.Checked = checked
	return result, err
}

func responseBody(body io.ReadCloser, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, int64(limit)+1))
	// Bound the drain too. A server can continue to send data until the deadline.
	_, drainErr := io.Copy(io.Discard, io.LimitReader(body, 4096))
	closeErr := body.Close()
	if len(data) > limit {
		return nil, outputLimit()
	}
	if errors.Join(err, drainErr, closeErr) != nil {
		return nil, Failure("source_http_failed", "cannot read the HTTP response")
	}
	return data, nil
}

func responseResult(title string, body []byte, last, next responseState) (Result, error) {
	next.Digest = precheckDigest(body)
	state, err := json.Marshal(next)
	if err != nil {
		return Result{}, err
	}
	result := Result{Items: []Item{}, State: state}
	if next.Digest != last.Digest {
		item := Item{Key: next.Digest, Title: title}
		if utf8.Valid(body) {
			item.Summary = SanitizeText(string(body), 1024)
		}
		if len(body) <= 2048 && jsontext.Value(body).Kind() == jsontext.KindBeginObject &&
			jsontext.Value(body).IsValid() {
			item.Attributes = bytes.Clone(body)
		}
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func selectJSON(data jsontext.Value, pointer jsontext.Pointer) (jsontext.Value, error) {
	invalid := Failure("source_output_invalid", "the response does not contain the JSON pointer")
	if !data.IsValid() {
		return nil, invalid
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(data))
	for token := range pointer.Tokens() {
		start, err := decoder.ReadToken()
		if err != nil {
			return nil, invalid
		}
		switch start.Kind() {
		case jsontext.KindBeginObject:
			for {
				key, err := decoder.ReadToken()
				if err != nil || key.Kind() != jsontext.KindString {
					return nil, invalid
				}
				if key.String() == token {
					break
				}
				if decoder.SkipValue() != nil {
					return nil, invalid
				}
			}
		case jsontext.KindBeginArray:
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || strconv.Itoa(index) != token {
				return nil, invalid
			}
			for range index {
				if decoder.SkipValue() != nil {
					return nil, invalid
				}
			}
		default:
			return nil, invalid
		}
	}
	value, err := decoder.ReadValue()
	if err != nil {
		return nil, invalid
	}
	return value.Clone(), nil
}
