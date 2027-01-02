-- +goose Up
-- +goose StatementBegin
CREATE TABLE player_external_ids
(
    scope                       text NOT NULL CHECK (scope ~ '[^[:space:]]'),
    external_id                 text NOT NULL CHECK (
        external_id COLLATE "C" ~ '^[0-9]+$' AND external_id COLLATE "C" ~ '[1-9]'
    ),
    player_id                   int  NOT NULL REFERENCES players (id) ON DELETE RESTRICT,
    confirmed_source_birth_date date CHECK (confirmed_source_birth_date <> DATE '0001-01-01'),
    PRIMARY KEY (scope, external_id)
);

CREATE INDEX player_external_ids_player_id_scope_idx ON player_external_ids (player_id, scope);

CREATE TABLE distinct_players
(
    player_id_1 int       NOT NULL REFERENCES players (id) ON DELETE RESTRICT,
    player_id_2 int       NOT NULL REFERENCES players (id) ON DELETE RESTRICT,
    created_at  timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (player_id_1, player_id_2),
    CHECK (player_id_1 < player_id_2)
);

CREATE TABLE game_sources
(
    game_id       int  NOT NULL PRIMARY KEY REFERENCES games (id) ON DELETE CASCADE,
    tournament_id int  NOT NULL,
    scope         text NOT NULL CHECK (scope ~ '[^[:space:]]'),
    external_id   text NOT NULL CHECK (
        external_id COLLATE "C" ~ '^[0-9]+$' AND external_id COLLATE "C" ~ '[1-9]'
    ),
    CONSTRAINT game_sources_tournament_scope_external_id_key UNIQUE (tournament_id, scope, external_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE game_sources;
DROP TABLE distinct_players;
DROP TABLE player_external_ids;
-- +goose StatementEnd
