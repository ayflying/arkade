-- 000017_k8s_stacks.up.sql
-- Kubernetes / K3s 声明式 YAML 应用编排与历史版本表：
-- 与 Docker Compose 编排表完全隔离，支持多文档 YAML 托管、乐观锁版本控制、
-- Server-Side Apply 发布记录及历史版本一键回滚（按 (agent_id, stack_name) 自动保留最近 20 版）。

CREATE TABLE k8s_stacks (
    agent_id        TEXT    NOT NULL,
    name            TEXT    NOT NULL,
    namespace       TEXT    NOT NULL DEFAULT 'default',
    content         TEXT    NOT NULL,
    version         INTEGER NOT NULL DEFAULT 1,
    active_revision INTEGER NOT NULL DEFAULT 1,
    last_status     TEXT    NOT NULL DEFAULT 'draft',
    last_error      TEXT    NOT NULL DEFAULT '',
    applied_at      BIGINT  NOT NULL DEFAULT 0,
    created_at      BIGINT  NOT NULL,
    updated_at      BIGINT  NOT NULL,
    PRIMARY KEY (agent_id, name)
);

CREATE INDEX idx_k8s_stacks_agent ON k8s_stacks (agent_id, updated_at DESC);

CREATE TABLE k8s_stack_revisions (
    id          TEXT    PRIMARY KEY,
    agent_id    TEXT    NOT NULL,
    stack_name  TEXT    NOT NULL,
    version     INTEGER NOT NULL,
    namespace   TEXT    NOT NULL DEFAULT 'default',
    content     TEXT    NOT NULL,
    source      TEXT    NOT NULL DEFAULT 'update',
    operator_id TEXT    NOT NULL DEFAULT '',
    note        TEXT    NOT NULL DEFAULT '',
    created_at  BIGINT  NOT NULL
);

CREATE UNIQUE INDEX idx_k8s_stack_revisions_ver
    ON k8s_stack_revisions (agent_id, stack_name, version);

CREATE INDEX idx_k8s_stack_revisions_lookup
    ON k8s_stack_revisions (agent_id, stack_name, version DESC);
