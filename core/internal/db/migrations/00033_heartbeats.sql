-- +goose Up
-- Each api, worker and scheduler process records that it is alive, so the
-- status page can tell which roles are running.
CREATE TABLE heartbeats (
    -- role@host:pid
    id         text PRIMARY KEY,
    role       text NOT NULL CHECK (role IN ('api', 'worker', 'scheduler')),
    host       text NOT NULL,
    version    text NOT NULL,
    started_at timestamptz NOT NULL,
    seen_at    timestamptz NOT NULL
);

-- +goose Down
DROP TABLE heartbeats;
