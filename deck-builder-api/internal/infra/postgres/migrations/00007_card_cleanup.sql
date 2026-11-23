-- +goose Up
-- La sincronización borra las cartas que el proveedor ya no manda. Una carta
-- que usa un mazo NUNCA se borra: RESTRICT lo garantiza en la base, incluso
-- para mazos privados que la sincronización no ve por RLS (los chequeos de
-- claves foráneas no pasan por RLS). Antes, borrar una carta la sacaba en
-- silencio de los mazos (CASCADE) o les quitaba el comandante (SET NULL).
ALTER TABLE deck_cards DROP CONSTRAINT deck_cards_card_id_fkey,
    ADD CONSTRAINT deck_cards_card_id_fkey FOREIGN KEY (card_id) REFERENCES cards(id) ON DELETE RESTRICT;
ALTER TABLE decks DROP CONSTRAINT decks_leader_card_id_fkey,
    ADD CONSTRAINT decks_leader_card_id_fkey FOREIGN KEY (leader_card_id) REFERENCES cards(id) ON DELETE RESTRICT;
ALTER TABLE decks DROP CONSTRAINT decks_partner_card_id_fkey,
    ADD CONSTRAINT decks_partner_card_id_fkey FOREIGN KEY (partner_card_id) REFERENCES cards(id) ON DELETE RESTRICT;

-- Resultado de la limpieza en cada corrida.
ALTER TABLE card_sync_runs
    ADD COLUMN removed     integer NOT NULL DEFAULT 0, -- cartas que el proveedor ya no manda, borradas
    ADD COLUMN kept_in_use integer NOT NULL DEFAULT 0; -- ídem, conservadas porque las usa algún mazo

-- +goose Down
ALTER TABLE card_sync_runs DROP COLUMN kept_in_use, DROP COLUMN removed;
ALTER TABLE decks DROP CONSTRAINT decks_partner_card_id_fkey,
    ADD CONSTRAINT decks_partner_card_id_fkey FOREIGN KEY (partner_card_id) REFERENCES cards(id) ON DELETE SET NULL;
ALTER TABLE decks DROP CONSTRAINT decks_leader_card_id_fkey,
    ADD CONSTRAINT decks_leader_card_id_fkey FOREIGN KEY (leader_card_id) REFERENCES cards(id) ON DELETE SET NULL;
ALTER TABLE deck_cards DROP CONSTRAINT deck_cards_card_id_fkey,
    ADD CONSTRAINT deck_cards_card_id_fkey FOREIGN KEY (card_id) REFERENCES cards(id) ON DELETE CASCADE;
