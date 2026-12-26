CREATE ROLE sms LOGIN PASSWORD 'sms';
CREATE SCHEMA sms AUTHORIZATION sms;
SET ROLE sms;

CREATE TABLE sms.messages (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    delivery_id     bigint NOT NULL,
    kind            text NOT NULL CHECK (kind IN ('on_the_way', 'result')),
    phone           text NOT NULL,
    body            text NOT NULL,
    status          text NOT NULL CHECK (status IN
        ('queued', 'sent', 'delivered', 'failed', 'skipped')),
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL,
    created_at      timestamptz NOT NULL,
    -- La clave de negocio. Un segundo "en camino" llega en un evento nuevo y
    -- legítimo: el event_id no lo frena, esto sí. Ver ADR-003.
    UNIQUE (delivery_id, kind)
);
CREATE INDEX ON sms.messages (next_attempt_at) WHERE status = 'queued';

-- Hace de base de datos del proveedor: lo que "llegó al teléfono".
CREATE TABLE sms.provider_received (
    idempotency_key text PRIMARY KEY,
    phone           text NOT NULL,
    body            text NOT NULL,
    received_at     timestamptz NOT NULL
);

CREATE TABLE sms.outbox (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic        text NOT NULL,
    key          text NOT NULL,
    payload      jsonb NOT NULL,
    published_at timestamptz
);
CREATE INDEX ON sms.outbox (id) WHERE published_at IS NULL;

RESET ROLE;
