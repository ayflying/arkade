-- 000016_host_metric_samples.up.sql
-- 宿主机资源每小时历史采样：按 UTC 整点小时聚合，保留最近 30 天（每台服务器最多约 720 行）。
--
-- 设计说明：
--   * 心跳周期（15-30 秒）由 Hub 节流为每台服务器每分钟最多写入一次，在数据库侧
--     通过 INSERT ... ON CONFLICT DO UPDATE 累加每小时的 sum / count / max，
--     既能得到准确的每小时均值与峰值，又保持 O(1) 恒定行数。
--   * 与 agents 表不建外键，服务器重建或短期下线后历史仍可在保留期内回看。

CREATE TABLE host_metric_samples (
    agent_id text NOT NULL,
    bucket_at bigint NOT NULL,
    sample_count integer NOT NULL DEFAULT 0,
    cpu_sum double precision NOT NULL DEFAULT 0,
    cpu_count integer NOT NULL DEFAULT 0,
    cpu_max double precision NOT NULL DEFAULT 0,
    mem_percent_sum double precision NOT NULL DEFAULT 0,
    mem_used_bytes bigint NOT NULL DEFAULT 0,
    mem_total_bytes bigint NOT NULL DEFAULT 0,
    mem_count integer NOT NULL DEFAULT 0,
    disk_percent_sum double precision NOT NULL DEFAULT 0,
    disk_used_bytes bigint NOT NULL DEFAULT 0,
    disk_total_bytes bigint NOT NULL DEFAULT 0,
    disk_count integer NOT NULL DEFAULT 0,
    load1_sum double precision NOT NULL DEFAULT 0,
    load_count integer NOT NULL DEFAULT 0,
    net_rx_sum double precision NOT NULL DEFAULT 0,
    net_tx_sum double precision NOT NULL DEFAULT 0,
    net_count integer NOT NULL DEFAULT 0,
    net_rx_max double precision NOT NULL DEFAULT 0,
    net_tx_max double precision NOT NULL DEFAULT 0,
    disk_read_sum double precision NOT NULL DEFAULT 0,
    disk_write_sum double precision NOT NULL DEFAULT 0,
    disk_io_count integer NOT NULL DEFAULT 0,
    last_at bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, bucket_at)
);

CREATE INDEX idx_host_metric_samples_bucket ON host_metric_samples (bucket_at);
