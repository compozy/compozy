CREATE TABLE agent_instance_carried_usage (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    period TEXT NOT NULL CHECK (period IN ('day', 'month')),
    period_key TEXT NOT NULL,
    generation INTEGER NOT NULL CHECK (generation > 0),
    total_tokens INTEGER NOT NULL CHECK (total_tokens >= 0),
    usd_total TEXT,
    has_unpriced_usage INTEGER NOT NULL CHECK (has_unpriced_usage IN (0, 1)),
    PRIMARY KEY (instance_id, period, period_key)
);
