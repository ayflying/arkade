package compose

// config_read.go 实现只读查询 Agent 本机工作区落盘的编排配置（compose.yml + .env），
// 供 Hub 执行配置漂移 Diff 对比或按用户显式选择「以线上为准同步到 Hub」。

import (
	"context"
	"os"
)

// ProjectConfigSnapshot 是 Agent 工作区某个已纳管编排的当前落盘快照。
type ProjectConfigSnapshot struct {
	Name       string
	Exists     bool
	Content    string
	EnvContent string
	HasEnv     bool
	ConfigHash string
	UpdatedAt  int64
}

// ReadProjectConfig 在项目锁保护下原子读取当前工作区的 compose.yml 与 .env。
// 若项目在本机尚不存在，返回 Exists=false（不报错），便于 Hub 明确区分「未同步」与「读取异常」。
func (m *Manager) ReadProjectConfig(ctx context.Context, name string) (ProjectConfigSnapshot, error) {
	n, err := cleanName(name)
	if err != nil {
		return ProjectConfigSnapshot{}, err
	}

	var snap ProjectConfigSnapshot
	err = m.withProject(ctx, n, func() error {
		snap = ProjectConfigSnapshot{Name: n}
		if !m.ws.Exists(n) {
			return nil
		}
		cfgPath, cerr := m.ws.ComposePath(n)
		if cerr != nil {
			return cerr
		}
		content, rerr := m.ws.Read(n)
		if rerr != nil {
			return rerr
		}
		envContent, eerr := m.ws.ReadEnv(n)
		if eerr != nil {
			return eerr
		}
		var updatedAt int64
		if info, serr := os.Stat(cfgPath); serr == nil {
			updatedAt = info.ModTime().UTC().Unix()
		}
		if envPath, perr := m.ws.EnvPath(n); perr == nil {
			if info, serr := os.Stat(envPath); serr == nil && info.ModTime().UTC().Unix() > updatedAt {
				updatedAt = info.ModTime().UTC().Unix()
			}
		}
		snap.Exists = true
		snap.Content = content
		snap.EnvContent = envContent
		snap.HasEnv = m.ws.EnvExists(n)
		snap.ConfigHash = HashProject(content, envContent)
		snap.UpdatedAt = updatedAt
		return nil
	})
	if err != nil {
		return ProjectConfigSnapshot{}, err
	}
	return snap, nil
}
