package handler

// compose_config.go 注册只读读取工作区配置的处理器（compose.config.read）。

import (
	"context"
	"encoding/json"

	"arkade/agent/internal/compose"
	"arkade/protocol/envelope"
)

func newComposeConfigReadHandler(mgr *compose.Manager) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		var p envelope.ComposeConfigReadPayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 name")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		name, nerr := normalizeComposeName(p.Name)
		if nerr != nil {
			return nil, nerr
		}
		snap, err := mgr.ReadProjectConfig(ctx, name)
		if err != nil {
			return nil, badRequestf("%v", err)
		}
		return envelope.ComposeConfigReadResult{
			Name:       snap.Name,
			Exists:     snap.Exists,
			Content:    snap.Content,
			EnvContent: snap.EnvContent,
			HasEnv:     snap.HasEnv,
			ConfigHash: snap.ConfigHash,
			UpdatedAt:  snap.UpdatedAt,
		}, nil
	}
}
