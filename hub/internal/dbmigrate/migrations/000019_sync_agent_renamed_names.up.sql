-- 000019_sync_agent_renamed_names.up.sql
-- 统一服务器名称存储：改名后不再在 agents.name 或 audit_logs.agent_name 中保留旧名称。

UPDATE agents
SET name = BTRIM(display_name),
    display_name = BTRIM(display_name)
WHERE BTRIM(display_name) <> ''
  AND (name <> BTRIM(display_name) OR display_name <> BTRIM(display_name));

UPDATE agents
SET display_name = BTRIM(name),
    name = BTRIM(name)
WHERE BTRIM(display_name) = ''
  AND BTRIM(name) <> '';

UPDATE audit_logs
SET agent_name = a.name
FROM agents a
WHERE audit_logs.agent_id = a.id
  AND a.name <> ''
  AND audit_logs.agent_name <> ''
  AND audit_logs.agent_name <> a.name;
