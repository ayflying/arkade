package httpx

// registry_wiring.go 把镜像仓库统一授权服务接入镜像拉取与 Compose 下发链路，
// 并在命中仓库凭据或前缀映射时写入脱敏的「凭据使用记录」审计（02 规格第 5 节）。
// 审计中只记操作人、目标服务器、镜像/编排名与仓库别名，绝不记录密码或账号明文。

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/audit"
	registrysvc "arkade/hub/internal/service/registry"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

func newImagePullRegistryResolver(svc *registrysvc.Service, db *store.DB, log *slog.Logger) agentlink.ImagePullRegistryResolver {
	if svc == nil {
		return nil
	}
	return func(ctx context.Context, agentID, ref string) (string, *envelope.RegistryAuth, error) {
		effectiveRef, auth, meta, err := svc.ResolveForImage(ctx, ref)
		if err != nil {
			return ref, nil, err
		}
		if meta != nil {
			detail := fmt.Sprintf("仓库: %s (%s)", meta.RegistryName, meta.ServerAddress)
			if meta.Rewritten {
				detail += fmt.Sprintf("；前缀映射: %s -> %s", ref, effectiveRef)
			}
			recordRegistryUseAudit(ctx, db, log, agentID, effectiveRef, detail)
		}
		return effectiveRef, auth, nil
	}
}

func newComposeRegistryResolver(svc *registrysvc.Service, db *store.DB, log *slog.Logger) func(ctx context.Context, agentID, stackName, composeYAML, envContent string) ([]envelope.RegistryAuth, error) {
	if svc == nil {
		return nil
	}
	return func(ctx context.Context, agentID, stackName, composeYAML, envContent string) ([]envelope.RegistryAuth, error) {
		auths, metas, err := svc.ResolveForCompose(ctx, composeYAML, envContent)
		if err != nil {
			return nil, err
		}
		if len(metas) > 0 {
			parts := make([]string, 0, len(metas))
			for _, m := range metas {
				parts = append(parts, fmt.Sprintf("%s(%s)", m.RegistryName, m.ServerAddress))
			}
			recordRegistryUseAudit(ctx, db, log, agentID, stackName, "编排拉取命中仓库: "+strings.Join(parts, ", "))
		}
		return auths, nil
	}
}

func recordRegistryUseAudit(ctx context.Context, db *store.DB, log *slog.Logger, agentID, target, detail string) {
	if db == nil {
		return
	}
	userID, username := "", "system"
	if u, ok := userFrom(ctx); ok {
		userID, username = u.ID, u.Username
	}
	agentName := ""
	if agentID != "" {
		if a, err := db.GetAgent(ctx, agentID); err == nil {
			agentName = a.EffectiveName()
		}
	}
	rec := audit.Record{
		ID:        audit.NewID(),
		UserID:    userID,
		Username:  username,
		AgentID:   agentID,
		AgentName: agentName,
		Action:    audit.ActionRegistryUse,
		Target:    target,
		Detail:    detail,
		Result:    audit.ResultSuccess,
		CreatedAt: time.Now().UTC(),
	}
	if err := db.WriteAudit(rec); err != nil && log != nil {
		log.Warn("写入镜像仓库凭据使用审计失败", "agent", agentID, "target", target, "err", err)
	}
}
