-- 000015_auto_adopt_enabled.up.sql
-- 为 system_settings 增加 auto_adopt_enabled 字段：控制后台是否自动扫描并接管外部 Compose 编排。
-- 默认开启（1）以保持既有行为；关闭（0）后后台不再自动接管外部项目，仅允许手动查看或登记。

ALTER TABLE system_settings
    ADD COLUMN auto_adopt_enabled INTEGER NOT NULL DEFAULT 1;
