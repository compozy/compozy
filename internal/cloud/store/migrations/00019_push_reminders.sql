-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
ALTER TABLE push_outbox DROP CONSTRAINT push_outbox_kind_check,
    ADD CONSTRAINT push_outbox_kind_check CHECK (kind IN ('needs_you', 'finished', 'resolved', 'test', 'reminder'));

-- +goose Down
-- A downgrade must wait until the outbox ages out every reminder. Keep existing rows intact.
ALTER TABLE push_outbox DROP CONSTRAINT push_outbox_kind_check,
    ADD CONSTRAINT push_outbox_kind_check CHECK (kind IN ('needs_you', 'finished', 'resolved', 'test'));
