package stacks

// conflict.go 统一构造编排乐观锁版本冲突的诊断错误。
//
// 当服务器上的编排文件被手动修改并触发自动同步（auto_sync）时，Hub 会安全地递增
// version 以防止旧提交静默覆盖服务器改动。本文件把最新 version、config_hash 与最近一次
// 变更来源（例如 auto_sync）一并返回，帮助 Web/CLI/MCP 调用方立即理解原因并刷新版本重试。

import (
	"context"
	"fmt"

	"arkade/hub/internal/controller"
)

func (c *Controller) versionConflictError(ctx context.Context, agentID, name string, expectedVersion int64) *controller.Error {
	details := map[string]any{}
	if expectedVersion > 0 {
		details["expected_version"] = expectedVersion
	}

	cur, err := c.d.DB.GetComposeStack(ctx, agentID, name)
	if err != nil {
		return controller.PublicFailure(
			"conflict",
			"编排版本已变化，请重新读取最新配置与 version 后再提交",
		).WithDetails(details)
	}

	details["current_version"] = cur.Version
	if cur.ConfigHash != "" {
		details["current_config_hash"] = cur.ConfigHash
	}

	latestSource := ""
	if revs, rerr := c.d.DB.ListComposeRevisions(ctx, agentID, name, 1); rerr == nil && len(revs) > 0 {
		latestSource = revs[0].Source
		if latestSource != "" {
			details["latest_source"] = latestSource
		}
	}

	var msg string
	switch {
	case expectedVersion > 0 && latestSource == "auto_sync":
		msg = fmt.Sprintf(
			"版本冲突：提交的 version=%d 已过期，当前最新版本为 %d（服务器上的编排文件发生过变更并已自动同步到 Hub）；请先重新读取最新配置与 version 后再提交",
			expectedVersion, cur.Version,
		)
	case expectedVersion > 0:
		msg = fmt.Sprintf(
			"版本冲突：提交的 version=%d 已过期，当前最新版本为 %d（配置已被其他操作更新）；请先重新读取最新配置与 version 后再提交",
			expectedVersion, cur.Version,
		)
	case latestSource == "auto_sync":
		msg = fmt.Sprintf(
			"配置冲突：当前最新版本为 %d（服务器上的编排文件发生过变更并已自动同步到 Hub）；请先重新读取最新配置与 version 后再提交",
			cur.Version,
		)
	default:
		msg = fmt.Sprintf(
			"配置冲突：当前最新版本为 %d（配置或哈希已变化）；请先重新读取最新配置与 version 后再提交",
			cur.Version,
		)
	}

	return controller.PublicFailure("conflict", msg).WithDetails(details)
}
