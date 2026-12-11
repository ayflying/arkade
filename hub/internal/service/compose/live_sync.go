package compose

// live_sync.go 实现「服务器直接修改编排文件 -> 自动同步回 Hub」的共用逻辑。
//
// 所有需要感知或读取线上实时配置的入口（编排列表、编排详情、配置读取、环境变量读取、
// 后台周期扫描）统一复用本文件，保证守卫条件、校验规则、乐观锁与历史版本记录完全一致。

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

// LiveSyncStore 抽象自动同步所需的最小存储能力，便于无库单测。
type LiveSyncStore interface {
	GetComposeStack(ctx context.Context, agentID, name string) (store.ComposeStack, error)
	UpdateComposeProject(ctx context.Context, agentID, name, content, envContent, configHash string, expectedVersion int64, at time.Time) (store.ComposeStack, bool, error)
	MarkComposeStackSynced(ctx context.Context, agentID, name string) error
	RecordComposeRevision(ctx context.Context, rev store.ComposeStackRevision, maxKeep int) error
}

// LiveConfigReader 抽象从 Agent 读取工作区实时配置的最小能力。
type LiveConfigReader interface {
	ComposeConfigRead(ctx context.Context, agentID string, req envelope.ComposeConfigReadPayload) (envelope.ComposeConfigReadResult, *agentlink.ConnError)
}

// CanAutoSyncLive 判断当前编排记录是否允许从服务器自动拉回覆盖。
//
// 仅在两端曾处于已同步基线（SyncedAt 非零且 UpdatedAt 不晚于 SyncedAt）时放行：
// 若 Hub 侧存在尚未下发的本地保存（例如 PatchEnv、仅回滚未部署或部署进行中），
// UpdatedAt 会晚于 SyncedAt 或 SyncedAt 为零，此时绝不用服务器旧文件覆盖 Hub 侧意图。
func CanAutoSyncLive(rec store.ComposeStack) bool {
	if rec.SyncedAt.IsZero() {
		return false
	}
	return !rec.UpdatedAt.After(rec.SyncedAt)
}

// ShouldAutoSyncLive 判断在已知远端哈希的前提下，是否应触发服务器到 Hub 的自动同步。
func ShouldAutoSyncLive(rec store.ComposeStack, remoteHash string) bool {
	if remoteHash == "" || remoteHash == rec.ConfigHash {
		return false
	}
	return CanAutoSyncLive(rec)
}

// SyncLiveFromAgent 读取 Agent 磁盘上最新的 compose.yml 与 .env，若有合法变更则通过 CAS 乐观锁自动同步到 Hub。
//
// 返回最终可用于展示的记录以及是否实际发生了同步更新：
//   - 服务器离线、不支持读取、文件缺失或校验不通过时静默降级返回原记录，不中断主请求；
//   - 并发写入撞锁时回读库中最新记录，绝不覆盖并发中的 Hub 保存；
//   - 同步成功后更新 synced_at 并标记历史版本来源为 auto_sync，保留完整可回滚轨迹。
func SyncLiveFromAgent(
	ctx context.Context,
	db LiveSyncStore,
	ops LiveConfigReader,
	log *slog.Logger,
	agentID string,
	rec store.ComposeStack,
) (store.ComposeStack, bool) {
	if db == nil || ops == nil || !CanAutoSyncLive(rec) {
		return rec, false
	}

	live, ce := ops.ComposeConfigRead(ctx, agentID, envelope.ComposeConfigReadPayload{Name: rec.Name})
	if ce != nil {
		if log != nil {
			log.Debug("自动同步编排配置时读取服务器文件失败，保持 Hub 现有记录", "agent", agentID, "name", rec.Name, "code", ce.Code)
		}
		return rec, false
	}
	if !live.Exists || strings.TrimSpace(live.Content) == "" {
		return rec, false
	}
	if err := ValidateContent(live.Content); err != nil {
		if log != nil {
			log.Warn("服务器编排 compose.yml 未通过校验，暂跳过自动同步", "agent", agentID, "name", rec.Name, "err", err)
		}
		return rec, false
	}
	if err := ValidateEnv(live.EnvContent); err != nil {
		if log != nil {
			log.Warn("服务器编排 .env 未通过校验，暂跳过自动同步", "agent", agentID, "name", rec.Name, "err", err)
		}
		return rec, false
	}

	hash := ProjectHash(live.Content, live.EnvContent)
	if hash == rec.ConfigHash && live.Content == rec.Content && live.EnvContent == rec.EnvContent {
		return rec, false
	}

	now := time.Now().UTC()
	updated, ok, err := db.UpdateComposeProject(ctx, agentID, rec.Name, live.Content, live.EnvContent, hash, rec.Version, now)
	if err != nil {
		if log != nil {
			log.Warn("自动同步服务器编排配置写库失败", "agent", agentID, "name", rec.Name, "err", err)
		}
		return rec, false
	}
	if !ok {
		// 并发请求已完成同步或用户刚在 Hub 保存：回读最新记录避免重复覆盖。
		if latest, gerr := db.GetComposeStack(ctx, agentID, rec.Name); gerr == nil {
			return latest, latest.ConfigHash == hash
		}
		return rec, false
	}

	if err := db.MarkComposeStackSynced(ctx, agentID, rec.Name); err != nil {
		if log != nil {
			log.Warn("自动同步后更新 synced_at 失败", "agent", agentID, "name", rec.Name, "err", err)
		}
	} else {
		syncedAt := time.Now().UTC()
		if syncedAt.Before(updated.UpdatedAt) {
			syncedAt = updated.UpdatedAt
		}
		updated.SyncedAt = syncedAt
	}

	_ = db.RecordComposeRevision(ctx, store.ComposeStackRevision{
		AgentID:    agentID,
		StackName:  rec.Name,
		Version:    updated.EffectiveRevision(),
		Content:    updated.Content,
		EnvContent: updated.EnvContent,
		ConfigHash: updated.ConfigHash,
		Source:     "auto_sync",
		Note:       "检测到服务器文件变更，已自动同步到 Hub",
		CreatedAt:  updated.UpdatedAt,
	}, store.DefaultMaxStackRevisions)

	if log != nil {
		log.Info("已自动同步服务器编排配置变更到 Hub", "agent", agentID, "name", rec.Name, "version", updated.Version)
	}
	return updated, true
}
