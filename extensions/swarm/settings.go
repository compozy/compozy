package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	maxLiveMembers     = 64
	maxLifetimeMembers = 256
	maxStallMinutes    = 60
	maxRetentionDays   = 3650
)

type settings struct {
	LiveMembers           int    `json:"default_live_members"`
	SpendTokens           *int64 `json:"default_spend_tokens"`
	Helpers               bool   `json:"helpers"`
	StallMinutes          int    `json:"stall_minutes"`
	FinishedRetentionDays int    `json:"finished_retention_days"`
}

type settingsInput struct {
	Get bool            `json:"get,omitempty"`
	Set *settingsUpdate `json:"set,omitempty"`
}

type settingsUpdate struct {
	LiveMembers           *int            `json:"default_live_members,omitempty"`
	SpendTokens           json.RawMessage `json:"default_spend_tokens,omitempty"`
	Helpers               *bool           `json:"helpers,omitempty"`
	StallMinutes          *int            `json:"stall_minutes,omitempty"`
	FinishedRetentionDays *int            `json:"finished_retention_days,omitempty"`
}

type settingsResult struct {
	Settings settings `json:"settings"`
}

func (s settings) limits() limits {
	return limits{LiveMembers: s.LiveMembers, SpendTokens: s.SpendTokens, Helpers: s.Helpers}
}

func readSettings(ctx context.Context, q rowQuery) (settings, error) {
	return startSettings(ctx, q, false)
}

func startSettings(ctx context.Context, q rowQuery, instance bool) (settings, error) {
	value := settings{LiveMembers: 8, Helpers: true, StallMinutes: 5}
	var raw []byte
	query := "SELECT value FROM settings WHERE key = 'defaults'"
	if instance {
		value.Helpers = false
		query = `SELECT json_object('default_live_members',json_extract(value,'$.default_live_members'),
 'stall_minutes',json_extract(value,'$.stall_minutes')) FROM settings WHERE key='defaults'`
	}
	err := q.QueryRowContext(ctx, query).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return value, nil
	}
	if err != nil {
		return settings{}, err
	}
	err = json.Unmarshal(raw, &value)
	return value, err
}

func configure(ctx context.Context, c call, input settingsInput) (settingsResult, error) {
	if c.caller.Kind != callerHuman {
		return settingsResult{}, forbidden("the operator")
	}
	if input.Set == nil {
		value, err := readSettings(ctx, c.db)
		return settingsResult{Settings: value}, err
	}
	if input.Get {
		return settingsResult{}, invalid("set", "send either get or set")
	}
	var value settings
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		value, err = readSettings(ctx, tx)
		if err != nil {
			return err
		}
		previousRetention := value.FinishedRetentionDays
		if err := input.Set.apply(&value); err != nil {
			return err
		}
		if previousRetention == 0 && value.FinishedRetentionDays > 0 {
			if _, err := tx.ExecContext(
				ctx,
				"UPDATE swarm_retention_state SET started_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')",
			); err != nil {
				return fmt.Errorf("record Swarm retention grace period: %w", err)
			}
		}
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('defaults', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, data)
		return err
	})
	return settingsResult{Settings: value}, err
}

func (u settingsUpdate) apply(s *settings) error {
	if u.LiveMembers != nil {
		if *u.LiveMembers < 1 || *u.LiveMembers > maxLiveMembers {
			return invalid("default_live_members", "use an integer from 1 to 64")
		}
		s.LiveMembers = *u.LiveMembers
	}
	if u.StallMinutes != nil {
		if *u.StallMinutes < 1 || *u.StallMinutes > maxStallMinutes {
			return invalid("stall_minutes", "use an integer from 1 to 60")
		}
		s.StallMinutes = *u.StallMinutes
	}
	if u.FinishedRetentionDays != nil {
		if *u.FinishedRetentionDays < 0 || *u.FinishedRetentionDays > maxRetentionDays {
			return invalid("finished_retention_days", "use an integer from 0 to 3650")
		}
		s.FinishedRetentionDays = *u.FinishedRetentionDays
	}
	if u.Helpers != nil {
		s.Helpers = *u.Helpers
	}
	if len(u.SpendTokens) != 0 {
		if err := json.Unmarshal(u.SpendTokens, &s.SpendTokens); err != nil ||
			(s.SpendTokens != nil && *s.SpendTokens < 1) {
			return invalid("default_spend_tokens", "use a positive integer or null")
		}
	}
	return nil
}
