package agentlink

import (
	"context"
	"testing"

	"arkade/protocol/envelope"
)

type capLocalExecutor struct {
	caps []string
}

func (c capLocalExecutor) Call(_ context.Context, _ string, _ []byte) ([]byte, *envelope.Error) {
	return []byte(`{}`), nil
}

func (c capLocalExecutor) Capabilities() []string {
	return c.caps
}

func TestRegistryCapabilitiesLocalAndRemote(t *testing.T) {
	reg := NewRegistry()

	// 离线节点返回 nil
	if got := reg.Capabilities("missing"); got != nil {
		t.Fatalf("离线节点应返回 nil，实际 = %v", got)
	}

	// 本机执行器（实现 CapabilityProvider）自动排序去重并返回防御副本
	if err := reg.RegisterLocal("agent-local", capLocalExecutor{
		caps: []string{"volume.create", "network.create", "network.create", "  ", "image.tag"},
	}); err != nil {
		t.Fatalf("RegisterLocal 失败: %v", err)
	}
	got := reg.Capabilities("agent-local")
	if len(got) != 3 || got[0] != "image.tag" || got[1] != "network.create" || got[2] != "volume.create" {
		t.Fatalf("本机能力清单异常: %v", got)
	}
	// 修改返回切片不能污染内部缓存
	got[0] = "tampered"
	again := reg.Capabilities("agent-local")
	if again[0] != "image.tag" {
		t.Fatalf("Registry.Capabilities 应返回防御副本，实际被外部修改为 %v", again)
	}

	// 远程连接握手能力清单
	conn := &connection{
		agentID:      "agent-remote",
		capabilities: normalizeCapabilities([]string{"container.list", "compose.list"}),
	}
	reg.Add(conn)
	remoteCaps := reg.Capabilities("agent-remote")
	if len(remoteCaps) != 2 || remoteCaps[0] != "compose.list" || remoteCaps[1] != "container.list" {
		t.Fatalf("远程能力清单异常: %v", remoteCaps)
	}
}
