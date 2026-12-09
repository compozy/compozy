package redact

import "strings"

// RegisteredTextStream redacts exact registered secrets across chunks of one text stream.
type RegisteredTextStream struct {
	pending string
}

// Append emits safe text and retains a trailing substring that could complete a secret.
func (s *RegisteredTextStream) Append(chunk string) string {
	secrets := RegisteredSecretSnapshot().values
	text := replaceRegisteredSecrets(s.pending+chunk, secrets)
	held := 0
	for _, secret := range secrets {
		for size := min(len(text), len(secret)-1); size > held; size-- {
			if strings.HasSuffix(text, secret[:size]) {
				held = size
				break
			}
		}
	}
	boundary := len(text) - held
	s.pending = strings.Clone(text[boundary:])
	return text[:boundary]
}

// Finish emits the incomplete suffix at a known end of the text stream.
func (s *RegisteredTextStream) Finish() string {
	text := s.pending
	s.pending = ""
	return text
}
