-- 镜像仓库统一授权配置（02 规格第 5 节）。
-- 密码/访问令牌采用 Hub 持久化主密钥 AEAD 加密存储（password_ciphertext），绝不存明文；
-- 支持多仓库并存与镜像前缀映射规则（rewrite_prefix -> rewrite_target），并通过 version 做并发锁。
CREATE TABLE IF NOT EXISTS image_registries (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'custom',
    server_address TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    password_ciphertext TEXT NOT NULL DEFAULT '',
    rewrite_prefix TEXT NOT NULL DEFAULT '',
    rewrite_target TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    version BIGINT NOT NULL DEFAULT 1,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_image_registries_name_lower
    ON image_registries (LOWER(name));
