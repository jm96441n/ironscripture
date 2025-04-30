-- +goose Up
-- +goose StatementBegin
SELECT 'up SQL query';
CREATE TABLE IF NOT EXISTS verses (
    date TEXT NOT NULL PRIMARY KEY,
    title TEXT NOT NULL,
    verse TEXT NOT NULL,
    source_data TEXT NOT NULL
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT 'down SQL query';
DROP TABLE IF EXISTS verses;
-- +goose StatementEnd
