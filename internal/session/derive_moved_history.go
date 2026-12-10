package session

import (
	"context"

	"github.com/compozy/compozy/internal/transcript"
)

// The copied prefix has its own sequence space. Offset the local suffix so a single
// cursor can page across both ranges without skipping or repeating an entry.
func readInheritedPage(
	ctx context.Context, reader transcript.Reader, query transcript.PageQuery,
	through, generation int64, copied movedTranscript,
) (transcript.Page, error) {
	query, err := query.Normalize()
	if err != nil {
		return transcript.Page{}, err
	}
	offset := int64(len(copied.Items))
	local := query
	local.ThroughSequence = &through
	if query.BeforeSequence != 0 {
		local.BeforeSequence = max(1, query.BeforeSequence-offset)
	}
	page, err := reader.TranscriptPage(ctx, local)
	if err != nil {
		return transcript.Page{}, err
	}
	if page.Generation != generation || page.MaxSequence != through {
		return transcript.Page{}, ErrInheritedTranscriptUnavailable
	}
	if offset == 0 {
		return page, nil
	}
	page.MaxSequence += offset
	for i := range page.Entries {
		page.Entries[i].StartSequence += offset
		page.Entries[i].Sequence += offset
	}
	switch {
	case query.MetadataOnly:
	case page.HasOlder:
		page.NextBeforeSequence += offset
	case len(page.Entries) == query.Limit:
		page.HasOlder = true
		page.NextBeforeSequence = page.Entries[0].StartSequence
	default:
		prefix, err := copied.page(transcript.PageQuery{
			BeforeSequence: query.BeforeSequence, Limit: query.Limit - len(page.Entries),
		})
		if err != nil {
			return transcript.Page{}, err
		}
		page.Entries = append(prefix.Entries, page.Entries...)
		page.HasOlder, page.NextBeforeSequence = prefix.HasOlder, prefix.NextBeforeSequence
	}
	return page, nil
}
