package session

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/transcript"
)

var replayJSONString = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

func quoteAgyReplayMessages(messages []transcript.Message) ([]transcript.Message, error) {
	return transformReplayMessages(messages, quoteReplaySlashCommands)
}

func unquoteAgyReplayMessages(messages []transcript.Message) ([]transcript.Message, error) {
	return transformReplayMessages(messages, func(value string) string {
		return strings.ReplaceAll(value, "/\u2060", "/")
	})
}

func transformReplayMessages(
	messages []transcript.Message, transform func(string) string,
) ([]transcript.Message, error) {
	payload, err := json.Marshal(messages)
	if err != nil {
		return nil, fmt.Errorf("session: encode replay for slash command quoting: %w", err)
	}
	// Decode string tokens so escaped newlines retain their command boundaries.
	payload = replayJSONString.ReplaceAllFunc(payload, func(token []byte) []byte {
		if err != nil {
			return token
		}
		var value string
		if err = json.Unmarshal(token, &value); err != nil {
			return token
		}
		quoted := transform(value)
		if quoted == value {
			return token
		}
		var encoded []byte
		encoded, err = json.Marshal(quoted)
		return encoded
	})
	if err != nil {
		return nil, fmt.Errorf("session: quote replay string: %w", err)
	}
	var quoted []transcript.Message
	if err := json.Unmarshal(payload, &quoted); err != nil {
		return nil, fmt.Errorf("session: decode quoted replay: %w", err)
	}
	return quoted, nil
}

func quoteReplaySlashCommands(text string) string {
	var result strings.Builder
	start := 0
	writeToken := func(end int) {
		token := text[start:end]
		if strings.HasPrefix(token, "/") && len(token) > 1 &&
			!strings.Contains(token[1:], "/") && !strings.HasPrefix(token, "/\u2060") {
			result.WriteString("/\u2060")
			result.WriteString(token[1:])
		} else {
			result.WriteString(token)
		}
	}
	for offset, char := range text {
		if !replayCommandWhitespace(char) {
			continue
		}
		writeToken(offset)
		result.WriteRune(char)
		start = offset + len(string(char))
	}
	writeToken(len(text))
	return result.String()
}

// ECMAScript whitespace excludes NEL and includes BOM, unlike unicode.IsSpace.
func replayCommandWhitespace(char rune) bool {
	return unicode.Is(unicode.Zs, char) || strings.ContainsRune("\t\n\v\f\r\u2028\u2029\ufeff", char)
}
