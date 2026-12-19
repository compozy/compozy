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

func panelProgressTab(
	ctx context.Context, db *swarmStore, id string, requested contracts.PanelRange, locale panelLanguage,
) (contracts.PanelTab, error) {
	var total int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM captures WHERE swarm_id = ?", id).Scan(&total); err != nil {
		return contracts.PanelTab{}, err
	}
	window := historyWindow(total, requested, progressWindowSize)
	series, err := panelCaptureSeries(ctx, db, id, window)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	block := panel.MediaStrip(contracts.PanelBlock{
		ID:     progressCaptures,
		Window: window,
		Series: series,
		Title:  locale.Text("No captures yet.", "Nenhuma captura ainda."),
		Text: locale.Text(
			"Members add captures when they change something you can see.",
			"Os membros adicionam capturas quando fazem alterações visíveis.",
		),
	})
	return panel.Tab(progressTab, locale.Text("Progress", "Progresso"), block), nil
}

func panelCaptureSeries(
	ctx context.Context,
	db *swarmStore,
	id string,
	window *contracts.PanelWindow,
) (series []contracts.PanelMediaSeries, err error) {
	if window == nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT series, seq, substr(caption, 1, 280), author_name,
		created_at, thumb_asset_id, asset_id
		FROM captures WHERE swarm_id = ? ORDER BY julianday(created_at), seq, rowid LIMIT ? OFFSET ?`,
		id, window.Last-window.First+1, window.First-1)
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
