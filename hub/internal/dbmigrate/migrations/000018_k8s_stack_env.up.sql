-- 000018_k8s_stack_env.up.sql
-- 为 Kubernetes / K3s 编排主表及历史快照表增加环境变量 .env（env_content）列，
-- 保持与 Docker Compose 编排一致的 .env 编辑、${VAR} 模板插值及版本回滚体验。

ALTER TABLE k8s_stacks
    ADD COLUMN IF NOT EXISTS env_content TEXT NOT NULL DEFAULT '';

ALTER TABLE k8s_stack_revisions
    ADD COLUMN IF NOT EXISTS env_content TEXT NOT NULL DEFAULT '';
