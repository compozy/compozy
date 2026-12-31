package providerproxy

import (
	"encoding/json"
	"strings"
)

func (c *client) containsSecret(s string) bool {
	return c.keys.client != "" && strings.Contains(s, c.keys.client) ||
		c.keys.management != "" && strings.Contains(s, c.keys.management)
}

// bodyLeaksSecret checks raw response text and, when body is JSON, every decoded JSON object key
// and string value at every nesting depth for the configured proxy keys.
func (c *client) bodyLeaksSecret(body string) bool {
	if c.keys.client == "" && c.keys.management == "" {
		return false
	}
	if c.containsSecret(body) {
		return true
	}
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if s, ok := tok.(string); ok && c.containsSecret(s) {
			return true
		}
	}
}
