CREATE TABLE IF NOT EXISTS metrics (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    labels      JSONB NOT NULL DEFAULT '{}',
    value       DOUBLE PRECISION NOT NULL,
    ts          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_metrics_name_ts ON metrics (name, ts DESC);
CREATE INDEX IF NOT EXISTS idx_metrics_labels ON metrics USING GIN (labels);

CREATE TABLE IF NOT EXISTS alert_rules (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    metric_name TEXT NOT NULL,
    label_match JSONB NOT NULL DEFAULT '{}',
    operator    TEXT NOT NULL CHECK (operator IN ('>', '<', '>=', '<=', '==')),
    threshold   DOUBLE PRECISION NOT NULL,
    for_seconds INTEGER NOT NULL DEFAULT 60,
    severity    TEXT NOT NULL DEFAULT 'warning',
    enabled     BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS alert_events (
    id          BIGSERIAL PRIMARY KEY,
    rule_id     BIGINT NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    fired_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at TIMESTAMPTZ,
    value_at_fire DOUBLE PRECISION NOT NULL,
    notified    BOOLEAN NOT NULL DEFAULT false
);
