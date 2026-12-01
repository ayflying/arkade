-- 000011_compose_stack_revisions.up.sql
-- 编排配置历史版本表：记录每次编排配置变更的完整快照（compose.yml 与 .env），
-- 支持查看历史版本 Diff 与按版本一键回滚（按 (agent_id, stack_name) 自动保留最近 20 版）。

CREATE TABLE compose_stack_revisions (
    id          TEXT    PRIMARY KEY,
    agent_id    TEXT    NOT NULL,
    stack_name  TEXT    NOT NULL,
    version     INTEGER NOT NULL,
    content     TEXT    NOT NULL,
    env_content TEXT    NOT NULL DEFAULT '',
    config_hash TEXT    NOT NULL,
    source      TEXT    NOT NULL DEFAULT 'update',
    operator_id TEXT    NOT NULL DEFAULT '',
    note        TEXT    NOT NULL DEFAULT '',
    created_at  BIGINT  NOT NULL
);

CREATE UNIQUE INDEX idx_compose_stack_revisions_ver
    ON compose_stack_revisions (agent_id, stack_name, version);

CREATE INDEX idx_compose_stack_revisions_lookup
    ON compose_stack_revisions (agent_id, stack_name, version DESC);
