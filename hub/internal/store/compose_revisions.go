package store

// compose_revisions.go 管理编排配置历史版本快照（compose_stack_revisions 表）。
//
// 设计原则：
//   - 每个 (agent_id, stack_name) 自动保留最近 DefaultMaxStackRevisions (20) 个版本，
//     超出上限时自动裁剪最老版本；
//   - 版本写入使用 ON CONFLICT DO NOTHING 保证幂等；
//   - 与 compose_stacks 联动：创建、保存更新、环境变量修改、漂移接管、备份恢复、版本回滚均留下版本记录。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/gogf/gf/v2/errors/gerror"
)

// DefaultMaxStackRevisions 是单个编排默认保留的配置历史版本数量。
const DefaultMaxStackRevisions = 20

// ComposeStackRevision 表示 compose_stack_revisions 表的一条历史配置快照。
type ComposeStackRevision struct {
	ID         string
	AgentID    string
	StackName  string
	Version    int64
	Content    string
	EnvContent string
	ConfigHash string
	Source     string
	OperatorID string
	Note       string
	CreatedAt  time.Time
}

func randomRevisionID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "rev-" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405")))
	}
	return "rev-" + hex.EncodeToString(b[:])
}

// RecordComposeRevision 记录一条编排配置历史版本，并在超出 maxKeep 时自动清理最老版本。
func (d *DB) RecordComposeRevision(ctx context.Context, rev ComposeStackRevision, maxKeep int) error {
	if rev.ID == "" {
		rev.ID = randomRevisionID()
	}
	if rev.Source == "" {
		rev.Source = "update"
	}
	if rev.CreatedAt.IsZero() {
		rev.CreatedAt = time.Now().UTC()
	}
	const insertQ = `
INSERT INTO compose_stack_revisions
    (id, agent_id, stack_name, version, content, env_content, config_hash, source, operator_id, note, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (agent_id, stack_name, version) DO UPDATE
SET source = EXCLUDED.source,
    operator_id = CASE WHEN EXCLUDED.operator_id <> '' THEN EXCLUDED.operator_id ELSE compose_stack_revisions.operator_id END,
    note = CASE WHEN EXCLUDED.note <> '' THEN EXCLUDED.note ELSE compose_stack_revisions.note END`
	if _, err := d.gdb.Exec(ctx, insertQ,
		rev.ID, rev.AgentID, rev.StackName, rev.Version, rev.Content, rev.EnvContent,
		rev.ConfigHash, rev.Source, rev.OperatorID, rev.Note, timeToUnix(rev.CreatedAt),
	); err != nil {
		return gerror.Wrap(err, "写入编排历史版本失败")
	}

	if maxKeep <= 0 {
		maxKeep = DefaultMaxStackRevisions
	}
	const pruneQ = `
DELETE FROM compose_stack_revisions
WHERE id IN (
    SELECT id FROM compose_stack_revisions
    WHERE agent_id = ? AND stack_name = ?
    ORDER BY version DESC
    OFFSET ?
)`
	if _, err := d.gdb.Exec(ctx, pruneQ, rev.AgentID, rev.StackName, maxKeep); err != nil {
		return gerror.Wrap(err, "清理过期编排历史版本失败")
	}
	return nil
}

// ListComposeRevisions 列出指定编排的配置历史版本（按 version 倒序，最新在前）。
func (d *DB) ListComposeRevisions(ctx context.Context, agentID, stackName string, limit int) ([]ComposeStackRevision, error) {
	if limit <= 0 || limit > DefaultMaxStackRevisions {
		limit = DefaultMaxStackRevisions
	}
	const q = `
SELECT id, agent_id, stack_name, version, content, env_content, config_hash, source, operator_id, note, created_at
FROM compose_stack_revisions
WHERE agent_id = ? AND stack_name = ?
ORDER BY version DESC
LIMIT ?`
	rows, err := d.gdb.GetAll(ctx, q, agentID, stackName, limit)
	if err != nil {
		return nil, gerror.Wrap(err, "查询编排历史版本失败")
	}
	out := make([]ComposeStackRevision, 0, len(rows))
	for _, r := range rows {
		out = append(out, ComposeStackRevision{
			ID:         r["id"].String(),
			AgentID:    r["agent_id"].String(),
			StackName:  r["stack_name"].String(),
			Version:    r["version"].Int64(),
			Content:    r["content"].String(),
			EnvContent: r["env_content"].String(),
			ConfigHash: r["config_hash"].String(),
			Source:     r["source"].String(),
			OperatorID: r["operator_id"].String(),
			Note:       r["note"].String(),
			CreatedAt:  unixToTime(r["created_at"].Int64()),
		})
	}
	return out, nil
}

// GetComposeRevision 读取指定版本号的历史配置快照。
func (d *DB) GetComposeRevision(ctx context.Context, agentID, stackName string, version int64) (ComposeStackRevision, error) {
	const q = `
SELECT id, agent_id, stack_name, version, content, env_content, config_hash, source, operator_id, note, created_at
FROM compose_stack_revisions
WHERE agent_id = ? AND stack_name = ? AND version = ?
LIMIT 1`
	r, err := d.gdb.GetOne(ctx, q, agentID, stackName, version)
	if err != nil {
		return ComposeStackRevision{}, gerror.Wrap(err, "查询编排历史版本详情失败")
	}
	if r.IsEmpty() {
		return ComposeStackRevision{}, ErrNotFound
	}
	return ComposeStackRevision{
		ID:         r["id"].String(),
		AgentID:    r["agent_id"].String(),
		StackName:  r["stack_name"].String(),
		Version:    r["version"].Int64(),
		Content:    r["content"].String(),
		EnvContent: r["env_content"].String(),
		ConfigHash: r["config_hash"].String(),
		Source:     r["source"].String(),
		OperatorID: r["operator_id"].String(),
		Note:       r["note"].String(),
		CreatedAt:  unixToTime(r["created_at"].Int64()),
	}, nil
}

// PurgeComposeRevisions 清除某个编排的所有配置历史版本（删除编排时调用）。
func (d *DB) PurgeComposeRevisions(ctx context.Context, agentID, stackName string) error {
	_, err := d.gdb.Exec(ctx, `DELETE FROM compose_stack_revisions WHERE agent_id = ? AND stack_name = ?`, agentID, stackName)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return gerror.Wrap(err, "清理编排历史版本失败")
	}
	return nil
}
