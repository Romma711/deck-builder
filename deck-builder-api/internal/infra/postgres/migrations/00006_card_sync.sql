-- +goose Up
-- Sincronización del catálogo desde proveedores externos (Fase 7).

-- variant: distingue artes alternativos/paralelos con el mismo nombre y
-- número (One Piece). Vacío = impresión normal.
ALTER TABLE cards ADD COLUMN variant varchar(50) NOT NULL DEFAULT '';
-- external_id: id de la carta en su proveedor (p. ej. el UUID de Scryfall).
-- NULL en cartas creadas a mano desde el editor.
ALTER TABLE cards ADD COLUMN external_id varchar(100);
-- Los nombres de Magic de dos caras ("A // B") pueden superar 100 caracteres.
ALTER TABLE cards ALTER COLUMN name TYPE varchar(200);

DROP INDEX uq_cards_identity;
CREATE UNIQUE INDEX uq_cards_identity ON cards(game_id, name, serial_set, variant);
CREATE UNIQUE INDEX uq_cards_external ON cards(game_id, external_id) WHERE external_id IS NOT NULL;
-- Búsqueda por subcadena (ILIKE '%x%') sobre un catálogo de ~100k cartas.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX idx_cards_name_trgm ON cards USING gin (name gin_trgm_ops);

-- Registro de cada corrida de sincronización.
CREATE TABLE card_sync_runs (
    id           uuid PRIMARY KEY,
    game_id      uuid        NOT NULL REFERENCES games(id),
    provider     varchar(30) NOT NULL,
    status       varchar(10) NOT NULL CHECK (status IN ('running', 'ok', 'failed')),
    seen         integer     NOT NULL DEFAULT 0, -- cartas leídas del proveedor
    skipped      integer     NOT NULL DEFAULT 0, -- excluidas a propósito (tokens, digitales...)
    changed      integer     NOT NULL DEFAULT 0, -- altas o cambios en el catálogo
    quarantined  integer     NOT NULL DEFAULT 0, -- rechazadas por el GameSpec
    error        text,
    started_at   timestamptz NOT NULL,
    finished_at  timestamptz
);
CREATE INDEX idx_card_sync_runs_game ON card_sync_runs(game_id, started_at DESC);

-- Cartas que el GameSpec rechazó en la última corrida, con el motivo.
CREATE TABLE card_quarantine (
    game_id     uuid         NOT NULL REFERENCES games(id),
    provider    varchar(30)  NOT NULL,
    external_id varchar(100) NOT NULL,
    name        varchar(200) NOT NULL,
    reason      text         NOT NULL,
    seen_at     timestamptz  NOT NULL,
    PRIMARY KEY (provider, external_id)
);

-- +goose Down
DROP TABLE card_quarantine;
DROP TABLE card_sync_runs;
DROP INDEX idx_cards_name_trgm;
DROP INDEX uq_cards_external;
DROP INDEX uq_cards_identity;
CREATE UNIQUE INDEX uq_cards_identity ON cards(game_id, name, serial_set);
ALTER TABLE cards ALTER COLUMN name TYPE varchar(100);
ALTER TABLE cards DROP COLUMN external_id;
ALTER TABLE cards DROP COLUMN variant;
