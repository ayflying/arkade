package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/errors/gerror"
)

// K8sStackRecord 表示 k8s_stacks 表中的一条 Kubernetes/K3s YAML 编排记录。
type K8sStackRecord struct {
	AgentID        string
	Name           string
	Namespace      string
	Content        string
	EnvContent     string
	Version        int64
	ActiveRevision int64
	LastStatus     string // draft / applied / failed
	LastError      string
	AppliedAt      int64
	CreatedAt      int64
	UpdatedAt      int64
}

// K8sStackRevision 表示 k8s_stack_revisions 表中的一条历史快照。
type K8sStackRevision struct {
	ID         string
	AgentID    string
	StackName  string
	Version    int64
	Namespace  string
	Content    string
	EnvContent string
	Source     string
	OperatorID string
	Note       string
	CreatedAt  int64
}

// ListK8sStacks 列出指定集群下由 Arkade 托管的所有 K8s YAML 编排。
func (d *DB) ListK8sStacks(ctx context.Context, agentID string) ([]K8sStackRecord, error) {
	const q = `
SELECT agent_id, name, namespace, content, version, active_revision, last_status, last_error, applied_at, created_at, updated_at
FROM k8s_stacks
WHERE agent_id = ?
ORDER BY name ASC`
	rows, err := d.gdb.GetAll(ctx, q, agentID)
	if err != nil {
		return nil, gerror.Wrap(err, "查询 K8s 编排列表失败")
	}
	out := make([]K8sStackRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, K8sStackRecord{
			AgentID:        r["agent_id"].String(),
			Name:           r["name"].String(),
			Namespace:      r["namespace"].String(),
			Content:        r["content"].String(),
			Version:        r["version"].Int64(),
			ActiveRevision: r["active_revision"].Int64(),
			LastStatus:     r["last_status"].String(),
			LastError:      r["last_error"].String(),
			AppliedAt:      r["applied_at"].Int64(),
			CreatedAt:      r["created_at"].Int64(),
			UpdatedAt:      r["updated_at"].Int64(),
		})
	}
	return out, nil
}

// GetK8sStack 获取单条 K8s YAML 编排记录。
func (d *DB) GetK8sStack(ctx context.Context, agentID, name string) (K8sStackRecord, error) {
	const q = `
SELECT agent_id, name, namespace, content, env_content, version, active_revision, last_status, last_error, applied_at, created_at, updated_at
FROM k8s_stacks
WHERE agent_id = ? AND name = ?`
	r, err := d.gdb.GetOne(ctx, q, agentID, name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return K8sStackRecord{}, ErrNotFound
		}
		return K8sStackRecord{}, gerror.Wrap(err, "查询 K8s 编排失败")
	}
	if r.IsEmpty() {
		return K8sStackRecord{}, ErrNotFound
	}
	return K8sStackRecord{
		AgentID:        r["agent_id"].String(),
		Name:           r["name"].String(),
		Namespace:      r["namespace"].String(),
		Content:        r["content"].String(),
		EnvContent:     r["env_content"].String(),
		Version:        r["version"].Int64(),
		ActiveRevision: r["active_revision"].Int64(),
		LastStatus:     r["last_status"].String(),
		LastError:      r["last_error"].String(),
		AppliedAt:      r["applied_at"].Int64(),
		CreatedAt:      r["created_at"].Int64(),
		UpdatedAt:      r["updated_at"].Int64(),
	}, nil
}

// CreateK8sStack 新建一条 K8s 编排记录，并同步写入第 1 版历史快照。
func (d *DB) CreateK8sStack(ctx context.Context, rec K8sStackRecord, operatorID, note string) (K8sStackRecord, error) {
	now := time.Now().UTC().Unix()
	if strings.TrimSpace(rec.Namespace) == "" {
		rec.Namespace = "default"
	}
	rec.Version = 1
	rec.ActiveRevision = 1
	if rec.LastStatus == "" {
		rec.LastStatus = "draft"
	}
	rec.CreatedAt = now
	rec.UpdatedAt = now

	const insertQ = `
INSERT INTO k8s_stacks
    (agent_id, name, namespace, content, env_content, version, active_revision, last_status, last_error, applied_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := d.gdb.Exec(ctx, insertQ,
		rec.AgentID, rec.Name, rec.Namespace, rec.Content, rec.EnvContent, rec.Version, rec.ActiveRevision,
		rec.LastStatus, rec.LastError, rec.AppliedAt, rec.CreatedAt, rec.UpdatedAt,
	); err != nil {
		if isUniqueViolation(err) {
			return K8sStackRecord{}, ErrConflict
		}
		return K8sStackRecord{}, gerror.Wrap(err, "创建 K8s 编排失败")
	}
	_ = d.RecordK8sStackRevision(ctx, K8sStackRevision{
		AgentID: rec.AgentID, StackName: rec.Name, Version: rec.Version,
		Namespace: rec.Namespace, Content: rec.Content, EnvContent: rec.EnvContent, Source: "create",
		OperatorID: operatorID, Note: note, CreatedAt: now,
	}, DefaultMaxStackRevisions)
	return rec, nil
}

// UpdateK8sStack 使用乐观锁更新 K8s 编排内容（含 .env）并记录新历史版本。
func (d *DB) UpdateK8sStack(ctx context.Context, agentID, name, namespace, content, envContent string, expectedVersion int64, source, operatorID, note string) (K8sStackRecord, error) {
	if strings.TrimSpace(namespace) == "" {
		namespace = "default"
	}
	now := time.Now().UTC().Unix()
	nextVer := expectedVersion + 1
	const updateQ = `
UPDATE k8s_stacks
SET namespace = ?, content = ?, env_content = ?, version = ?, active_revision = ?, updated_at = ?
WHERE agent_id = ? AND name = ? AND version = ?`
	res, err := d.gdb.Exec(ctx, updateQ, namespace, content, envContent, nextVer, nextVer, now, agentID, name, expectedVersion)
	if err != nil {
		return K8sStackRecord{}, gerror.Wrap(err, "更新 K8s 编排失败")
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		if _, gerr := d.GetK8sStack(ctx, agentID, name); errors.Is(gerr, ErrNotFound) {
			return K8sStackRecord{}, ErrNotFound
		}
		return K8sStackRecord{}, ErrConflict
	}
	if source == "" {
		source = "update"
	}
	_ = d.RecordK8sStackRevision(ctx, K8sStackRevision{
		AgentID: agentID, StackName: name, Version: nextVer,
		Namespace: namespace, Content: content, EnvContent: envContent, Source: source,
		OperatorID: operatorID, Note: note, CreatedAt: now,
	}, DefaultMaxStackRevisions)
	return d.GetK8sStack(ctx, agentID, name)
}

// RecordK8sStackApplyStatus 记录最近一次 Server-Side Apply 结果。
func (d *DB) RecordK8sStackApplyStatus(ctx context.Context, agentID, name, status, lastErr string) error {
	now := time.Now().UTC().Unix()
	const q = `
UPDATE k8s_stacks
SET last_status = ?, last_error = ?, applied_at = ?, updated_at = ?
WHERE agent_id = ? AND name = ?`
	_, err := d.gdb.Exec(ctx, q, status, lastErr, now, now, agentID, name)
	return err
}

// DeleteK8sStack 删除一条 K8s 编排记录及其全部历史版本。
func (d *DB) DeleteK8sStack(ctx context.Context, agentID, name string) error {
	res, err := d.gdb.Exec(ctx, `DELETE FROM k8s_stacks WHERE agent_id = ? AND name = ?`, agentID, name)
	if err != nil {
		return gerror.Wrap(err, "删除 K8s 编排失败")
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	_, _ = d.gdb.Exec(ctx, `DELETE FROM k8s_stack_revisions WHERE agent_id = ? AND stack_name = ?`, agentID, name)
	return nil
}

// RecordK8sStackRevision 写入一条历史快照并按上限裁剪最老记录。
func (d *DB) RecordK8sStackRevision(ctx context.Context, rev K8sStackRevision, maxKeep int) error {
	if rev.ID == "" {
		rev.ID = randomRevisionID()
	}
	if rev.CreatedAt == 0 {
		rev.CreatedAt = time.Now().UTC().Unix()
	}
	const insertQ = `
INSERT INTO k8s_stack_revisions
    (id, agent_id, stack_name, version, namespace, content, env_content, source, operator_id, note, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (agent_id, stack_name, version) DO NOTHING`
	if _, err := d.gdb.Exec(ctx, insertQ,
		rev.ID, rev.AgentID, rev.StackName, rev.Version, rev.Namespace,
		rev.Content, rev.EnvContent, rev.Source, rev.OperatorID, rev.Note, rev.CreatedAt,
	); err != nil {
		return gerror.Wrap(err, "写入 K8s 编排历史版本失败")
	}
	if maxKeep <= 0 {
		maxKeep = DefaultMaxStackRevisions
	}
	const pruneQ = `
DELETE FROM k8s_stack_revisions
WHERE id IN (
    SELECT id FROM k8s_stack_revisions
    WHERE agent_id = ? AND stack_name = ?
    ORDER BY version DESC
    OFFSET ?
)`
	_, _ = d.gdb.Exec(ctx, pruneQ, rev.AgentID, rev.StackName, maxKeep)
	return nil
}

// ListK8sStackRevisions 列出指定编排的历史快照（最新在前）。
func (d *DB) ListK8sStackRevisions(ctx context.Context, agentID, stackName string, limit int) ([]K8sStackRevision, error) {
	if limit <= 0 || limit > DefaultMaxStackRevisions {
		limit = DefaultMaxStackRevisions
	}
	const q = `
SELECT id, agent_id, stack_name, version, namespace, content, env_content, source, operator_id, note, created_at
FROM k8s_stack_revisions
WHERE agent_id = ? AND stack_name = ?
ORDER BY version DESC
LIMIT ?`
	rows, err := d.gdb.GetAll(ctx, q, agentID, stackName, limit)
	if err != nil {
		return nil, gerror.Wrap(err, "查询 K8s 编排历史版本失败")
	}
	out := make([]K8sStackRevision, 0, len(rows))
	for _, r := range rows {
		out = append(out, K8sStackRevision{
			ID:         r["id"].String(),
			AgentID:    r["agent_id"].String(),
			StackName:  r["stack_name"].String(),
			Version:    r["version"].Int64(),
			Namespace:  r["namespace"].String(),
			Content:    r["content"].String(),
			EnvContent: r["env_content"].String(),
			Source:     r["source"].String(),
			OperatorID: r["operator_id"].String(),
			Note:       r["note"].String(),
			CreatedAt:  r["created_at"].Int64(),
		})
	}
	return out, nil
}

// GetK8sStackRevision 获取指定版本号的历史快照。
func (d *DB) GetK8sStackRevision(ctx context.Context, agentID, stackName string, version int64) (K8sStackRevision, error) {
	const q = `
SELECT id, agent_id, stack_name, version, namespace, content, env_content, source, operator_id, note, created_at
FROM k8s_stack_revisions
WHERE agent_id = ? AND stack_name = ? AND version = ?`
	r, err := d.gdb.GetOne(ctx, q, agentID, stackName, version)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return K8sStackRevision{}, ErrNotFound
		}
		return K8sStackRevision{}, gerror.Wrap(err, "查询 K8s 编排历史版本失败")
	}
	if r.IsEmpty() {
		return K8sStackRevision{}, ErrNotFound
	}
	return K8sStackRevision{
		ID:         r["id"].String(),
		AgentID:    r["agent_id"].String(),
		StackName:  r["stack_name"].String(),
		Version:    r["version"].Int64(),
		Namespace:  r["namespace"].String(),
		Content:    r["content"].String(),
		EnvContent: r["env_content"].String(),
		Source:     r["source"].String(),
		OperatorID: r["operator_id"].String(),
		Note:       r["note"].String(),
		CreatedAt:  r["created_at"].Int64(),
	}, nil
}
