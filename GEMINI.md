# Gemini CLI Context: IMP (Basketball Statistics Collector)

This project, named **IMP**, is a Go-based service designed to collect basketball match statistics from various external providers and persist them in a PostgreSQL database.

See [Argus architecture decisions](docs/adr) for data access, NBA providers, team names and player identity. [ADR-0001](docs/adr/0001-argus-api-data-access.md) describes a planned change. The API still reads the tables directly. Check the shared IMP vault before changing the database or webhook contract and update the corresponding contract there.

## Project Overview

*   **Purpose:** Collects games, team stats, and player stats from providers like `ESPN_NBA`, `API_NBA`, `API_BASKETBALL`, `INFOBASKET`, and `SPORTOTEKA`.
*   **Architecture:** Follows **Hexagonal Architecture (Ports and Adapters)**:
    *   `app/internal/core`: Domain entities and models (e.g., `games`, `players`, `tournament_poll_logs`).
    *   `app/internal/ports`: Interfaces (contracts) for repositories and providers.
    *   `app/internal/adapters`: Implementations of ports (GORM for DB, specific provider logic).
    *   `app/internal/service`: Business logic, orchestration (scheduler, processor, persistence).
    *   `app/internal/infra`: Low-level HTTP clients, transformers for external APIs, and infrastructure factories.
*   **Main Components:**
    *   **Scheduler:** A background worker (`app/cmd/scheduler`) that manages distributed workers for each tournament with staggered start times.
    *   **Debug Server:** A small HTTP server (`app/cmd/debug-server`) for manual triggers and debugging.
    *   **Persistence:** Uses GORM to interact with PostgreSQL.
    *   **Poll Logging:** Every poll cycle is recorded in `tournament_poll_logs` for audit and determining the next poll interval.

## Technologies

*   **Language:** Go 1.25
*   **Database:** PostgreSQL
*   **ORM:** GORM
*   **Logging:** [composite_logger](https://github.com/Consolushka/golang.composite_logger) (Supports Console, File, and Telegram)
*   **Testing:** Testify, GoMock
*   **Rate Limiting:** golang.org/x/time/rate
*   **Migrations:** Goose
    *   ARG-3 adds three empty tables. `player_external_ids` maps each `(scope, external_id)` to one player. `distinct_players` stores confirmed pairs of different people with the smaller ID first. `game_sources` tracks one source per game and enforces uniqueness of `(tournament_id, scope, external_id)`. The existing player and game keys stay unchanged.
*   **Linting:** golangci-lint

## Building and Running

The project uses a `Makefile` for common tasks:

*   **Setup:** `make setup` (copies `.example.env` to `.env`).
*   **Infrastructure:**
    *   `make start`: Run PostgreSQL in background (Docker).
    *   `make stop`: Stop PostgreSQL.
*   **Running:**
    *   `make run-scheduler`: Start the background worker.
    *   `make run-debug`: Start the debug HTTP server (default port `:8080`).
*   **Database:**
    *   `make migrate`: Apply database migrations.
    *   `make create-migration name=<name>`: Create a new migration file.
*   **Quality:**
    *   `make test`: Run all tests quickly.
    *   `make test-with-coverage`: Run tests and generate coverage report (mocks excluded).
    *   `make lint`: Run `golangci-lint`.

## Development Conventions

*   **Strict Layering:** Never import `adapters` or `infra` directly into `core` or `service`. Use `ports` (interfaces).
*   **Pure Transformers:** Transformers in `app/internal/infra/<provider>` MUST be pure functions. They only map data and NEVER make network calls.
    *   **Data Normalization:** All percentage-based statistics (e.g., Field Goals Percentage) MUST be normalized to the `0.0 - 1.0` range (where 1.0 represents 100%) before being mapped to core entities, ensuring consistency across different providers.
    *   **Home Team Flag:** `game_team_stats.is_home` is set by the persistence service from the `HomeTeamStat`/`AwayTeamStat` role, not by transformers. The column has no default; a partial unique index allows at most one home row per game. The API reads this column (shared DB contract).
*   **Provider requests**. In `endpoints.go`, define the provider’s `Endpoints` type and build URLs, query parameters and API key header names. In `client.go`, embed `Endpoints` and handle key values, rate limits, timeouts, HTTP calls and errors. Test URL construction offline in `endpoints_test.go` and capture requests with `httptest` in `client_test.go`.
*   **Game import**
    *   A missing calendar array or a count mismatch (API NBA `results`, Sportoteka `totalCount`) fails the poll. A bad box score skips one game with one warning. Sportoteka uses the exact date range for manual runs and only counts `startRole == "Player"`.
    *   Infobasket uses a validated lowercase `leadHost` in URLs, scopes and calendar filenames. Refresh the schedule after 24 hours or on a manual run. Read status and scores from the current box score.
    *   When the game key matches, compare the home and away team IDs and any game IDs from the same source. Reject a reused source key for a different game in the same tournament.
    *   Require a start time and players on both sides. Reject repeated player IDs across the entire game. Look up all player links together. Fetch a bio only for an unlinked ID when it can supply a missing name or date.
    *   Use `GameTransaction.Within` to save the game, source, both teams’ stats, player records, links and player stats together. Lock existing players in ascending ID order and recheck links. With no link, use the exact name and calendar day. A new ID without a birth date can use an unoccupied name and `0001-01-01`. Ambiguity rolls back the game.
    *   Retry once on a race for a player or link. Count the game and send `game-imported` only after `SaveGame` commits a new game.
*   **Naming:**
    *   Repositories should have interfaces in `ports` and implementations in `adapters/<name>_repo/gorm.go`.
    *   Constructors should follow the `NewGormRepo(...)` pattern.
    *   Receiver names in GORM adapters should be `g`.
*   **Resilience:** All long-running goroutines (scheduler workers) MUST use `defer composite_logger.Recover(ctx)` to handle panics.
*   **Testing Strategy:** 
    *   Run import, locking and rollback tests on a dedicated PostgreSQL database on `127.0.0.1` with a name starting with `argus_test_`. Set `ARGUS_TEST_POSTGRES_DSN` and put Goose on `PATH`. Apply migrations in a separate schema per scenario. Remove only that schema. Skip this suite when the DSN is absent. See the [PostgreSQL test runbook](docs/runbooks/postgres-tests.md).
    *   Use SQLite in-memory for repository testing (`app/pkg/dbtest`).
    *   Follow transactional pattern (`Begin`/`Rollback`) in `testify/suite` for isolation and speed.
    *   All Stats Providers MUST be covered by unit tests using `MockClientInterface`.
*   **Mocking:** Use `gomock` for testing. Mocks should be updated whenever an interface in `ports` changes.
*   **Documentation:** Always update `AGENTS.md` when architectural or significant logic changes are made.
*   **Environment:** Use `.env` for configuration. Mandatory variables include `DB_*` settings, provider API keys, rate limits, and logger settings.
*   **Team matching and game title:**
    *   `games.title` = `<home teams.alias> - <away teams.alias>`. It is built by the processor (`GameStatEntity.AssignTeams`) from aliases stored in the DB before the "game already exists" check; transformers do not fill it.
    *   A team is looked up by `(scope, external_id)` in `team_external_ids`, with `(name, home_town)` as the fallback (by name only when the provider gives no home town), after which the link is saved. `scope` is the provider name (Infobasket: `INFOBASKET:<leadHost>`). Only the processor creates teams. Before registering a tournament of a new Sportoteka league, run the check query from `AGENTS.md`; on a mismatch do not register the tournament until the Sportoteka adapter gets its own `scope`.
    *   Every new `teams` row logs a `New team created` warning so the owner can verify the alias.
    *   A manual `teams.alias` edit must be one transaction together with `UPDATE games.title` for that team's games (the title is part of the game key). Do it between polls of that team's tournaments and check afterwards that no game was saved twice under the old title.
    *   A wrong team-to-provider-id link is reset with a delete from `team_external_ids`; teams reached by two ids within one `scope` are found with a grouping query. Both queries are listed in `AGENTS.md`.

### Player review

The `app/cmd/players` CLI reads only database settings. It validates IDs before connecting. The `PlayerReviewRepo` port handles distinct pairs, verified links and merges. A merge previews a read-only snapshot by default. With `--apply`, lock both players and their direct neighbors in ascending ID order, then recheck the full plan. Restart the transaction if a new neighbor needs a lock. Reject a direct distinct mark, overlapping stats for one game and team, loss of a known date or missing date confirmations. Move stats, links and marks before deleting the source player in the same transaction. No webhook is emitted.

### Duplicate detection

`service.PlayerReport` reads players, distinct pairs, team history and last games in a single read-only, repeatable-read transaction. The detector considers name equality, initials and reversed two-word names. A one-letter typo or a shared team requires the same known birth date. Exclude reviewed pairs before counting. For the last game, exclude deleted tournaments before ranking by scheduled time and game ID descending, then team ID ascending. Include zero minutes and games without a source.

`Daily` only loads last games for 1–50 pairs. `Full` streams the results in ID order after the transaction closes, using a second pass in memory. An error reading or closing the snapshot prevents any output.

### Player report delivery

Each scheduler process checks all players on startup and every 24 hours, even with no active tournaments. Recover from panics on each run. Send no warning for zero pairs, all details for 1–50 pairs, and a single count with the limit and the command `players report --stdout` above 50. The CLI runs a fresh query and streams all pairs without Telegram formatting.

Use `providers.NewGameStatsSource(scope)` for last games and incomplete roster warnings. Keep `GameStatsSource` limited to `GameStatsEndpoint`. Use `http.Endpoint.RequiresKey()` to label protected URLs without loading credentials or constructing clients. For `composite_logger.Warn`, keep only the pair count in context. Limit each numbered part to 3500 UTF-16 units, keep dates with URLs and wait four seconds between parts. Escape only parentheses and backslashes in addition to the logger’s own escaping. Test with a fake sender.

## Directory Structure Highlights

*   `app/cmd/`: Entry points for the application.
*   `app/database/migrations/`: SQL migration files managed by Goose.
*   `app/internal/adapters/`: Database and external provider implementations.
*   `app/internal/core/`: Domain models.
*   `app/internal/ports/`: Interface definitions.
*   `app/internal/service/`: Core business logic and orchestrators.
*   `app/internal/infra/logger/`: Factory for configuring the external `composite_logger`.
