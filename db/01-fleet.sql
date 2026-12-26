-- Un solo Postgres, tres módulos que no se pueden mirar entre sí.
--
-- ¿Por qué un usuario por módulo y no solo un esquema? Porque un esquema es una
-- convención: cualquiera puede hacer JOIN "por esta vez". Con usuarios separados
-- la base contesta "permission denied" y la separación deja de depender de la
-- disciplina. Las claves son de desarrollo: ningún puerto de datos se publica.
CREATE ROLE fleet LOGIN PASSWORD 'fleet';
CREATE SCHEMA fleet AUTHORIZATION fleet;
SET ROLE fleet;

CREATE TABLE fleet.drones (
    id     text PRIMARY KEY,
    status text NOT NULL DEFAULT 'free' CHECK (status IN ('free', 'busy'))
);
INSERT INTO fleet.drones (id) VALUES ('dron-1'), ('dron-2'), ('dron-3');

CREATE TABLE fleet.deliveries (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    destination    text NOT NULL,
    customer_phone text NOT NULL,
    status         text NOT NULL CHECK (status IN
        ('queued', 'assigned', 'flying', 'signal_lost', 'delivered', 'failed')),
    -- Crece de a uno por cambio de estado: con eso, quien consume reconoce un
    -- evento viejo o repetido sin guardar la lista de los que ya vio.
    version        int NOT NULL,
    drone_id       text REFERENCES fleet.drones (id),
    took_off_at    timestamptz,
    -- -1 y no 0: la primera muestra es la 0 y se descarta todo seq <= last_seq.
    last_seq       int NOT NULL DEFAULT -1,
    last_lat       float,
    last_lng       float,
    -- Cuándo LLEGÓ la última muestra, no cuándo se emitió.
    last_seen_at   timestamptz,
    created_at     timestamptz NOT NULL
);
CREATE INDEX ON fleet.deliveries (status);

-- El evento se guarda junto con el cambio que cuenta. Ver ADR-002.
CREATE TABLE fleet.outbox (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic        text NOT NULL,
    key          text NOT NULL,
    payload      jsonb NOT NULL,
    published_at timestamptz
);
CREATE INDEX ON fleet.outbox (id) WHERE published_at IS NULL;

RESET ROLE;
