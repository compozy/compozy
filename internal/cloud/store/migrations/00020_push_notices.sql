-- SPDX-License-Identifier: FSL-1.1-MIT

-- +goose Up
ALTER TABLE push_registrations ADD COLUMN notices boolean NOT NULL DEFAULT false;
ALTER TABLE push_outbox ADD COLUMN dispatch_possible boolean NOT NULL DEFAULT false;
ALTER TABLE push_outbox DROP CONSTRAINT push_outbox_kind_check,
    ADD CONSTRAINT push_outbox_kind_check
        CHECK (kind IN ('needs_you', 'finished', 'resolved', 'test', 'reminder', 'notice'));

-- +goose Down
-- Preserve notice receipts and explicit preferences until the old schema can represent all rows.
ALTER TABLE push_outbox DROP CONSTRAINT push_outbox_kind_check,
    ADD CONSTRAINT push_outbox_kind_check CHECK (kind IN ('needs_you', 'finished', 'resolved', 'test', 'reminder'));
ALTER TABLE push_registrations ADD CONSTRAINT push_no_notices CHECK (NOT notices);
ALTER TABLE push_registrations DROP COLUMN notices;
ALTER TABLE push_outbox DROP COLUMN dispatch_possible;
