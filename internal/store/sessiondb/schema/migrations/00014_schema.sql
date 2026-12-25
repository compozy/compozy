-- +goose Up
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN discarded_turns INTEGER NOT NULL DEFAULT 0 CHECK(discarded_turns >= 0);
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN discarded_messages INTEGER NOT NULL DEFAULT 0 CHECK(discarded_messages >= 0);
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN stopped_active_turn INTEGER NOT NULL DEFAULT 0 CHECK(stopped_active_turn IN (0, 1));
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN finalized INTEGER NOT NULL DEFAULT 0 CHECK(finalized IN (0, 1));
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN final_generation INTEGER NOT NULL DEFAULT 0 CHECK(final_generation >= 0);
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN final_max_sequence INTEGER NOT NULL DEFAULT 0 CHECK(final_max_sequence >= 0);

-- Deterministically mark legacy receipts whose rewind audit event exists as finalized;
-- any pre-upgrade cut interrupted before audit stays finalized = 0 for recovery.
UPDATE conversation_rewind_receipts
SET finalized = 1,
    final_generation = generation,
    final_max_sequence = max_sequence
WHERE EXISTS (
    SELECT 1 FROM events
    WHERE events.id = 'rewind:' || conversation_rewind_receipts.idempotency_key
);
