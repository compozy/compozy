-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
-- A null locale keeps the English default until the next sign-in.
ALTER TABLE accounts ADD COLUMN locale text CHECK (locale IN ('en', 'pt-BR'));
ALTER TABLE account_deletion_jobs ADD COLUMN locale text CHECK (locale IN ('en', 'pt-BR'));

-- +goose Down
ALTER TABLE account_deletion_jobs DROP COLUMN locale;
ALTER TABLE accounts DROP COLUMN locale;
