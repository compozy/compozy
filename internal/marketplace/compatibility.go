package marketplace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/Masterminds/semver/v3"
)

// CompatibilityDocument keeps version requirements separate from the strict released v3 feed.
type CompatibilityDocument struct {
	FeedDigestSHA256 string            `json:"feed_digest_sha256"`
	MinimumVersions  map[string]string `json:"minimum_versions"`
}

// ApplyCompatibility binds requirements to the exact feed and archive bytes before publication.
func ApplyCompatibility(document *Document, feed, raw []byte) error {
	compatibility, err := decodeCompatibility(feed, raw, decodeStrict)
	if err != nil {
		return err
	}
	for index := range document.Entries {
		if err := compatibility.applyMinimum(&document.Entries[index]); err != nil {
			return fmt.Errorf("%w: %w", ErrCatalogValidation, err)
		}
	}
	return nil
}

func decodeCompatibility(feed, raw []byte, decode documentDecoder) (*CompatibilityDocument, error) {
	var compatibility CompatibilityDocument
	if err := decode(raw, &compatibility); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(feed)
	if compatibility.FeedDigestSHA256 != hex.EncodeToString(digest[:]) {
		return nil, fmt.Errorf("%w: compatibility metadata does not match the extension feed", ErrCatalogValidation)
	}
	return &compatibility, nil
}

// applyMinimum stores the version requirement of the exact archive in the entry payload.
func (c *CompatibilityDocument) applyMinimum(entry *Entry) error {
	minimum, exists := c.MinimumVersions[entry.DigestSHA256]
	if !exists {
		return fmt.Errorf("missing compatibility requirement for %q", entry.EntryID)
	}
	// An explicit empty requirement represents a portable package with no native minimum.
	if _, err := semver.StrictNewVersion(minimum); minimum != "" && err != nil {
		return fmt.Errorf("invalid minimum version for %q: %w", entry.EntryID, err)
	}
	var payload pluginEntry
	if err := json.Unmarshal(entry.Payload, &payload); err != nil {
		return err
	}
	payload.MinCompozyVersion = minimum
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	entry.Payload = encoded
	return nil
}
