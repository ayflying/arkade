-- 000014_compose_stack_active_revision.up.sql
-- 为 compose_stacks 增加 active_revision 字段：记录当前生效的配置历史版本号。
-- 与乐观锁 version 解耦后，回滚到某个历史版本（例如从 v4 回滚到 v3）只会将
-- active_revision 切回 3 并递增乐观锁 version，不再重复创建新的回滚快照；
-- 下次基于 v3 编辑保存时，新快照编号仍按历史最大版本 + 1 连续递增（v5）。

ALTER TABLE compose_stacks
    ADD COLUMN active_revision INTEGER NOT NULL DEFAULT 0;

UPDATE compose_stacks
SET active_revision = version
WHERE active_revision = 0;
