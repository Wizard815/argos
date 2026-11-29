-- +goose Up
-- activity only grows, and captures is pruned to its newest rows, so both
-- change all day. Postgres re-reads a table's statistics after a tenth of it
-- has changed; at 150,000 rows that is 15,000. After an unclean stop (a crash,
-- a container killed before Postgres finished) it also forgets how much has
-- changed, and may not re-read them for days. Until it does the planner works
-- from old row counts and can pass over the time-ordered indexes.
ALTER TABLE activity SET (autovacuum_analyze_scale_factor = 0.02, autovacuum_vacuum_scale_factor = 0.05);
ALTER TABLE captures SET (autovacuum_analyze_scale_factor = 0.02, autovacuum_vacuum_scale_factor = 0.05);

-- Statistics now, rather than at the next threshold. ANALYZE reads a sample
-- and is allowed inside the migration's transaction.
ANALYZE activity;
ANALYZE captures;

-- +goose Down
ALTER TABLE activity RESET (autovacuum_analyze_scale_factor, autovacuum_vacuum_scale_factor);
ALTER TABLE captures RESET (autovacuum_analyze_scale_factor, autovacuum_vacuum_scale_factor);
