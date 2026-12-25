package marketplace

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/marketplace/pluginsource"
)

var errDuplicateFeedEntry = errors.New("marketplace catalog entry repeats an earlier entry")

// decodeKnownFields ignores each field that this version does not know. The published feed can be newer
// than an installed daemon, thus an optional field must not stop the catalog.
func decodeKnownFields(raw []byte, destination any) error {
	if err := json.Unmarshal(raw, destination); err != nil {
		return fmt.Errorf("%w: decode JSON: %w", ErrCatalogDecode, err)
	}
	return nil
}

// decodeFeed reads the published feed for the daemon. It leaves out each entry that this version cannot
// use and names it in the source diagnostics. It fails when no entry remains.
func decodeFeed(raw []byte) (*Document, error) {
	header, err := decodeDocumentHeader(raw, decodeKnownFields)
	if err != nil {
		return nil, classifyDocumentError(err)
	}
	document := &Document{
		ManifestVersion: ManifestVersion,
		GeneratedAt:     header.generatedAt,
		Entries:         make([]Entry, 0, len(header.entries)),
	}
	entryIDs := make(map[string]bool, len(header.entries))
	installSlugs := make(map[string]bool, len(header.entries))
	for index, entryRaw := range header.entries {
		entry, err := decodeExtensionEntry(entryRaw, decodeKnownFields)
		if err == nil && (entryIDs[entry.EntryID] || installSlugs[entry.InstallSlug]) {
			err = fmt.Errorf(
				"%w: entry_id %q, install_slug %q",
				errDuplicateFeedEntry,
				entry.EntryID,
				entry.InstallSlug,
			)
		}
		if err != nil {
			document.Diagnostics = append(document.Diagnostics, skippedFeedEntry(feedEntryLabel(entryRaw, index), err))
			continue
		}
		entryIDs[entry.EntryID], installSlugs[entry.InstallSlug] = true, true
		document.Entries = append(document.Entries, entry)
	}
	return requireUsableEntries(document)
}

// applyFeedCompatibility binds version requirements to the exact feed. An entry without a readable
// requirement is left out, because the daemon cannot decide if it supports that archive.
func applyFeedCompatibility(document *Document, feed, raw []byte) (*Document, error) {
	compatibility, err := decodeCompatibility(feed, raw, decodeKnownFields)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(document.Entries))
	for index := range document.Entries {
		entry := document.Entries[index]
		if err := compatibility.applyMinimum(&entry); err != nil {
			document.Diagnostics = append(document.Diagnostics, skippedFeedEntry(entry.EntryID, err))
			continue
		}
		entries = append(entries, entry)
	}
	document.Entries = entries
	return requireUsableEntries(document)
}

// decodeFeedPresets reads the published presets for the daemon with the same rules as decodeFeed.
func decodeFeedPresets(raw []byte) (*PresetDocument, error) {
	header, err := decodeDocumentHeader(raw, decodeKnownFields)
	if err != nil {
		return nil, classifyDocumentError(err)
	}
	document := &PresetDocument{
		ManifestVersion: ManifestVersion,
		GeneratedAt:     header.generatedAt.Format(time.RFC3339),
		Entries:         make([]Preset, 0, len(header.entries)),
	}
	registrations := newPresetRegistrations(len(header.entries))
	for index, entryRaw := range header.entries {
		var preset Preset
		err := decodeKnownFields(entryRaw, &preset)
		if err == nil {
			err = registrations.add(&preset)
		}
		if err != nil {
			label := strings.TrimSpace(preset.Name)
			if label == "" {
				label = feedEntryPosition(index)
			}
			document.Diagnostics = append(document.Diagnostics, skippedFeedEntry(label, err))
			continue
		}
		document.Entries = append(document.Entries, preset)
	}
	if len(document.Entries) == 0 && len(document.Diagnostics) > 0 {
		return nil, noUsableEntryError(document.Diagnostics[0])
	}
	return document, nil
}

// requireUsableEntries keeps an empty feed legal, but refuses a feed in which every entry was left out.
func requireUsableEntries(document *Document) (*Document, error) {
	if len(document.Entries) == 0 && len(document.Diagnostics) > 0 {
		return nil, noUsableEntryError(document.Diagnostics[0])
	}
	return document, nil
}

func noUsableEntryError(first pluginsource.Diagnostic) error {
	return fmt.Errorf("%w: no entry is usable: %s", ErrCatalogValidation, first.Message)
}

func skippedFeedEntry(label string, cause error) pluginsource.Diagnostic {
	code := diagnosticcontract.CodeMarketplacePluginInvalid
	if errors.Is(cause, errDuplicateFeedEntry) {
		code = diagnosticcontract.CodeMarketplacePluginDuplicate
	}
	return pluginsource.Diagnostic{
		Plugin: label,
		Code:   code,
		Message: diagnostics.RedactAndBound(
			fmt.Sprintf("%q is not listed: %v", label, cause),
			maxStoredErrorBytes,
		),
	}
}

// feedEntryLabel names a refused entry by its id, or by its position when the id is not readable.
func feedEntryLabel(raw []byte, index int) string {
	var identity struct {
		EntryID string `json:"entry_id"`
	}
	if err := json.Unmarshal(raw, &identity); err != nil {
		return feedEntryPosition(index)
	}
	entryID := strings.TrimSpace(identity.EntryID)
	if !entryIDPattern.MatchString(entryID) {
		return feedEntryPosition(index)
	}
	return entryID
}

func feedEntryPosition(index int) string {
	return fmt.Sprintf("entries[%d]", index)
}
