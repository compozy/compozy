package swarm

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	progressTab      = "progress"
	progressCaptures = "progress-captures"
)

// panelProgressTab serves only the public read of the old tab.
//
// Deprecated: v0.10.0 removes this tab. Overview and each member view have the images.
func panelProgressTab(
	ctx context.Context, db *swarmStore, id string, requested contracts.PanelRange, locale panelLanguage,
) (contracts.PanelTab, error) {
	block, err := panelCaptures(ctx, db, id, requested, locale)
	block.Title, block.Text = locale.text("swarm_captures_empty"), locale.text("swarm_captures_hint")
	return panel.Tab(progressTab, locale.text("swarm_progress"), block), err
}

// panelCaptures shows the images of all members. It has no window when no image exists.
func panelCaptures(
	ctx context.Context, db *swarmStore, id string, requested contracts.PanelRange, locale panelLanguage,
) (contracts.PanelBlock, error) {
	var total int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM captures WHERE swarm_id = ?", id).Scan(&total); err != nil {
		return contracts.PanelBlock{}, err
	}
	window := historyWindow(total, requested, progressWindowSize)
	series, err := panelCaptureSeries(ctx, db, id, "", window, requested.From == 0)
	return panel.MediaStrip(contracts.PanelBlock{
		ID: progressCaptures, Role: roleImages, Title: locale.text("swarm_images"), Window: window, Series: series,
	}), err
}

// panelCaptureSeries reads the captures of one author, or of all authors when author is empty.
// The first image of a series is the state before the change. With opening, the result also has the
// first image of each series in the window, although that image can be older than the window.
func panelCaptureSeries(
	ctx context.Context,
	db *swarmStore,
	id, author string,
	window *contracts.PanelWindow,
	opening bool,
) (series []contracts.PanelMediaSeries, err error) {
	if window == nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `WITH ordered AS (
			SELECT series, seq, substr(caption, 1, 280) AS caption, author_name, created_at, thumb_asset_id, asset_id,
				ROW_NUMBER() OVER (ORDER BY julianday(created_at), seq, rowid) AS position,
				ROW_NUMBER() OVER (PARTITION BY series ORDER BY julianday(created_at), seq, rowid) AS place
			FROM captures WHERE swarm_id = ?1 AND (?2 = '' OR author_name = ?2))
		SELECT series, seq, caption, author_name, created_at, thumb_asset_id, asset_id
		FROM ordered WHERE position BETWEEN ?3 AND ?4
			OR (?5 AND place = 1 AND series IN (SELECT series FROM ordered WHERE position BETWEEN ?3 AND ?4))
		ORDER BY position`, id, author, window.First, window.Last, opening)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	positions := make(map[string]int)
	for rows.Next() {
		var title, original string
		var seq int64
		var item contracts.PanelMedia
		if err := rows.Scan(&title, &seq, &item.Caption, &item.Meta, &item.Time, &item.Asset, &original); err != nil {
			return nil, err
		}
		item.Ref = strconv.FormatInt(seq, 10)
		index, exists := positions[title]
		if !exists {
			index = len(series)
			positions[title] = index
			series = append(series, panelCaptureSeriesLabel(title))
		}
		series[index].Items = append(series[index].Items, item)
		series[index].Originals = append(series[index].Originals, original)
	}
	return series, rows.Err()
}

func panelCaptureSeriesLabel(name string) contracts.PanelMediaSeries {
	if utf8.RuneCountInString(name) <= 64 {
		return contracts.PanelMediaSeries{ID: name, Title: name}
	}
	return contracts.PanelMediaSeries{
		ID:    fmt.Sprintf("%x", sha256.Sum256([]byte(name))),
		Title: string([]rune(name)[:64]),
	}
}
