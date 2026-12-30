-- +goose Up
-- +goose StatementBegin
ALTER TABLE tournaments
    ADD COLUMN overtime_duration integer DEFAULT 5 CHECK (overtime_duration > 0);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE tournaments DROP COLUMN overtime_duration;
-- +goose StatementEnd
