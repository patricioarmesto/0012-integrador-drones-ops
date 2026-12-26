CREATE ROLE channel LOGIN PASSWORD 'channel';
CREATE SCHEMA channel AUTHORIZATION channel;
SET ROLE channel;

-- Lo único que el canal recuerda de una entrega: hasta qué versión la conoce.
CREATE TABLE channel.deliveries (
    delivery_id  bigint PRIMARY KEY,
    last_version int NOT NULL
);

CREATE TABLE channel.messages (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author      text NOT NULL,
    text        text NOT NULL,
    -- Los mensajes de personas llevan los dos en NULL. Para UNIQUE, dos NULL son
    -- distintos: la regla de abajo solo alcanza a los avisos automáticos.
    delivery_id bigint,
    kind        text,
    occurred_at timestamptz NOT NULL, -- cuándo pasó
    resolved_at timestamptz,          -- solo para la alerta de señal
    created_at  timestamptz NOT NULL, -- cuándo se supo
    UNIQUE (delivery_id, kind)
);

RESET ROLE;
