-- +goose Up
-- Postgres only (autovacuum settings). The two migration sets keep the same
-- version numbers, so SQLite gets this one as a no-op.
SELECT 1;

-- +goose Down
SELECT 1;
