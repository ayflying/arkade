CREATE TABLE compose_backup_schedules (
    agent_id TEXT NOT NULL,
    stack_name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    cron_expr TEXT NOT NULL,
    include_volumes INTEGER NOT NULL DEFAULT 0 CHECK (include_volumes IN (0, 1)),
    last_run_at BIGINT NOT NULL DEFAULT 0,
    last_status TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    next_run_at BIGINT NOT NULL DEFAULT 0,
    updated_at BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, stack_name),
    FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE CASCADE
);

CREATE INDEX idx_compose_backup_schedules_due
    ON compose_backup_schedules(enabled, next_run_at);
