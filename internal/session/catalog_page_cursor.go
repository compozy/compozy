package session

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

func decodeSessionListCursor(raw string, fingerprint string, sortKey string) (*store.SessionCatalogPosition, error) {
	if raw == "" {
		return nil, nil
	}
	position, err := listcursor.Decode[store.SessionCatalogPosition](
		raw,
		sessionListCursorVersion,
		sessionListCursorKind,
		fingerprint,
		listcursor.DefaultMaxEncodedSize,
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrListCursorInvalid, err)
	}
	if err := position.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrListCursorInvalid, err)
	}
	if position.LabelVersion != "" {
		return &position, nil
	}
	if sortKey == ListSortName && position.Name == nil {
		return nil, fmt.Errorf("%w: name cursor key is required", ErrListCursorInvalid)
	}
	if sortKey == ListSortNavigator && position.NavigatorBand == nil {
		return nil, fmt.Errorf("%w: navigator cursor band is required", ErrListCursorInvalid)
	}
	if sortKey == ListSortPinned && (position.PinPosition == nil || strings.TrimSpace(position.PinRootID) == "") {
		return nil, fmt.Errorf("%w: pinned cursor key is required", ErrListCursorInvalid)
	}
	if sortKey == ListSortManual && (position.ManualFolderRank == nil || position.ManualPosition == nil) {
		return nil, fmt.Errorf("%w: manual cursor keys are required", ErrListCursorInvalid)
	}
	position.PrimaryAt = position.PrimaryAt.UTC()
	position.SecondaryAt = position.SecondaryAt.UTC()
	position.CreatedAt = position.CreatedAt.UTC()
	position.ID = strings.TrimSpace(position.ID)
	position.PinRootID = strings.TrimSpace(position.PinRootID)
	return &position, nil
}

func encodeSessionListCursor(fingerprint string, position store.SessionCatalogPosition) (string, error) {
	encoded, err := listcursor.Encode(
		sessionListCursorVersion,
		sessionListCursorKind,
		fingerprint,
		position,
	)
	if err != nil {
		return "", fmt.Errorf("session: encode list cursor: %w", err)
	}
	// A burst of rank changes must never produce a cursor our decoder would reject.
	if len(position.LabelDisplaced) != 0 && len(encoded) > listcursor.DefaultMaxEncodedSize {
		return "", store.LabelFailure("stale", nil)
	}
	return encoded, nil
}

func sessionListPageCursor(query ListQuery) (string, *store.SessionCatalogPosition, error) {
	fingerprint, err := sessionListFingerprintForQuery(query)
	if err != nil {
		return "", nil, err
	}
	after, err := decodeSessionListCursor(query.Cursor, fingerprint, query.Sort)
	if err == nil && after != nil && (query.Labels.Enabled() != (after.LabelVersion != "") ||
		query.Labels.Enabled() && (after.LabelAnchor == "" || (query.Sort == store.LabelSort) != (after.LabelKey != nil))) {
		return "", nil, ErrListCursorInvalid
	}
	return fingerprint, after, err
}
