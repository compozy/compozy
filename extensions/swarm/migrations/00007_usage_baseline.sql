-- +goose Up
ALTER TABLE members ADD COLUMN usage_baseline_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE members ADD COLUMN usage_baseline_cost REAL;
ALTER TABLE members ADD COLUMN usage_baseline_currency TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE members DROP COLUMN usage_baseline_currency;
ALTER TABLE members DROP COLUMN usage_baseline_cost;
ALTER TABLE members DROP COLUMN usage_baseline_tokens;
