package store

// agents.go 是 Agent 记录的仓储层。
//
// 职责边界：这里只做持久化，不做在线状态判断。
// 「在线」是连接层实时掌握的，数据库里的 status 只是最后快照，用于重启后展示。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gerror"

	"arkade/hub/internal/dao"
	"arkade/hub/internal/model/do"
	"arkade/hub/internal/model/entity"
)

// AgentRecord 是 agents 表的一行。
type AgentRecord struct {
	ID             string
	Name           string
	Status         string
	Version        string
	Runtime        string
	RuntimeVersion string
	LastSeen       int64
	Labels         map[string]string
	CreatedAt      int64
	UpdatedAt      int64

	// DisplayName 是用户可编辑的服务器名称，与 Name 保持同步。
	//
	// 改名时 Name 与 DisplayName 会一并更新，重连握手不会再回写为主机名，
	// 避免旧名称继续残留在存储、列表、监控指标或审计日志里。
	DisplayName string
	// Note 是自由备注，给人读，不参与任何筛选或权限判断。
	Note string
	// DirectAddress 是管理员指定的浏览器访问主机，不参与 Agent 连接和服务端网络请求。
	DirectAddress string
	// Disabled 为真时，该 Agent 的握手请求会被拒绝。
	Disabled bool

	// Preprovisioned 表示这条记录是管理员预建的（先建记录、后部署机器）。
	//
	// 为什么单独用一个列，而不是"有没有凭据行"推导：
	// 重置密钥时会先删旧凭据行再插新的，那一瞬间凭据行是不存在的；
	// 若用"没有凭据行"来推断"不是专属服务器"，
	// 这条记录会在那个窗口里暂时变成可被**共享 token 认领**的状态——
	// 那是提权。标记必须独立持久化。
	Preprovisioned bool
}

// EffectiveName 返回服务器当前的有效展示名称。
//
// 统一读取口径：优先 DisplayName，其次 Name，最后兜底 ID。
// 改名时 Name 与 DisplayName 会同步更新，此方法保证任何残留的历史数据
// 都不会把旧名称泄漏到接口、监控指标或审计日志中。
func (r AgentRecord) EffectiveName() string {
	if v := strings.TrimSpace(r.DisplayName); v != "" {
		return v
	}
	if v := strings.TrimSpace(r.Name); v != "" {
		return v
	}
	return r.ID
}

// agentFields 返回 agents 表要查询的列名，顺序与 agentFromRecord 的读取顺序一致。
//
// 集中在一处，避免 List 与 Get 两处列顺序不一致——这类错位只在运行时
// 把字段串到一起，编译期发现不了。
func agentFields() []string {
	c := dao.Agents.Columns()
	return []string{
		c.Id, c.Name, c.Status, c.Version, c.Runtime, c.RuntimeVersion,
		c.LastSeen, c.Labels, c.CreatedAt, c.UpdatedAt,
		c.DisplayName, c.Note, c.Disabled, c.Preprovisioned, c.DirectAddress,
	}
}

// agentFromEntity 把 entity 行转成 AgentRecord，是唯一的转换实现。
//
// 抽出来是为了让 ListAgents 与 GetAgent 共用同一份转换口径，
// 将来加字段只需改这一处。时间列显式转 int64（entity 生成成 int）。
func agentFromEntity(e entity.Agents) AgentRecord {
	var out AgentRecord
	out.ID = e.Id
	out.Name = e.Name
	out.Status = e.Status
	out.Version = e.Version
	out.Runtime = e.Runtime
	out.RuntimeVersion = e.RuntimeVersion
	out.LastSeen = int64(e.LastSeen)
	out.Labels = parseLabels(e.Labels)
	out.CreatedAt = int64(e.CreatedAt)
	out.UpdatedAt = int64(e.UpdatedAt)
	out.DisplayName = e.DisplayName
	out.Note = e.Note
	out.Disabled = e.Disabled != 0
	out.Preprovisioned = e.Preprovisioned != 0
	out.DirectAddress = e.DirectAddress
	return out
}

// UpsertAgent 写入或更新 Agent 记录（握手与心跳时调用）。
//
// 使用「先查后改」而不是 INSERT OR REPLACE：后者会重建整行（触发级联删除），
// 不利于后续迁移数据库。
func (d *DB) UpsertAgent(ctx context.Context, rec AgentRecord) error {
	labelsRaw, err := json.Marshal(rec.Labels)
	if err != nil {
		return gerror.Wrap(err, "序列化 Agent 标签失败")
	}
	c := dao.Agents.Columns()

	return d.TxModel(ctx, func(ctx context.Context, tx gdb.TX) error {
		exist, err := tx.Model(dao.Agents.Table()).Ctx(ctx).
			Where(c.Id, rec.ID).
			Count()
		if err != nil {
			return gerror.Wrap(err, "查询 Agent 是否存在失败")
		}

		if exist == 0 {
			effectiveName := strings.TrimSpace(rec.DisplayName)
			if effectiveName == "" {
				effectiveName = strings.TrimSpace(rec.Name)
			}
			if effectiveName == "" {
				effectiveName = rec.ID
			}
			_, err := tx.Model(dao.Agents.Table()).Ctx(ctx).Data(do.Agents{
				Id:             rec.ID,
				Name:           effectiveName,
				DisplayName:    effectiveName,
				Status:         rec.Status,
				Version:        rec.Version,
				Runtime:        rec.Runtime,
				RuntimeVersion: rec.RuntimeVersion,
				LastSeen:       rec.LastSeen,
				Labels:         string(labelsRaw),
				CreatedAt:      rec.CreatedAt,
				UpdatedAt:      rec.UpdatedAt,
			}).Insert()
			if err != nil {
				return gerror.Wrap(err, "写入 Agent 失败")
			}
			return nil
		}

		// 握手仅刷新运行状态；标签、名称与备注由管理员维护，重连不得把已改过的名字覆盖回主机名。
		var existing entity.Agents
		if err := tx.Model(dao.Agents.Table()).Ctx(ctx).
			Fields(c.Name, c.DisplayName).
			Where(c.Id, rec.ID).
			Scan(&existing); err != nil {
			return gerror.Wrap(err, "读取已有 Agent 名称失败")
		}
		data := do.Agents{
			Status:         rec.Status,
			Version:        rec.Version,
			Runtime:        rec.Runtime,
			RuntimeVersion: rec.RuntimeVersion,
			LastSeen:       rec.LastSeen,
			UpdatedAt:      rec.UpdatedAt,
		}
		existingEffective := strings.TrimSpace(existing.DisplayName)
		if existingEffective == "" {
			existingEffective = strings.TrimSpace(existing.Name)
		}
		if existingEffective == "" {
			fallback := strings.TrimSpace(rec.DisplayName)
			if fallback == "" {
				fallback = strings.TrimSpace(rec.Name)
			}
			if fallback != "" {
				data.Name = fallback
				data.DisplayName = fallback
			}
		} else if strings.TrimSpace(existing.Name) != existingEffective || strings.TrimSpace(existing.DisplayName) != existingEffective {
			// 若历史行存在 name 与 display_name 不一致，借重连顺带收敛为当前有效名称。
			data.Name = existingEffective
			data.DisplayName = existingEffective
		}
		_, err = tx.Model(dao.Agents.Table()).Ctx(ctx).
			Where(c.Id, rec.ID).
			Data(data).
			Update()
		if err != nil {
			return gerror.Wrap(err, "更新 Agent 失败")
		}
		return nil
	})
}

// ListAgents 返回全部 Agent，按创建时间升序，保证界面顺序稳定。
func (d *DB) ListAgents(ctx context.Context) ([]AgentRecord, error) {
	c := dao.Agents.Columns()
	var ents []entity.Agents
	if err := scanAll(ctx, d.gdb.Model(dao.Agents.Table()).Fields(agentFields()).
		Order(c.CreatedAt+" ASC").Order(c.Id+" ASC"), &ents); err != nil {
		return nil, gerror.Wrap(err, "查询 Agent 列表失败")
	}

	out := make([]AgentRecord, 0, len(ents))
	for _, e := range ents {
		out = append(out, agentFromEntity(e))
	}
	return out, nil
}

// GetAgent 按 ID 查单个 Agent。
func (d *DB) GetAgent(ctx context.Context, id string) (AgentRecord, error) {
	var e entity.Agents
	err := scanOne(ctx, d.gdb.Model(dao.Agents.Table()).Fields(agentFields()).
		Where(dao.Agents.Columns().Id, id), &e)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return AgentRecord{}, ErrNotFound
		}
		return AgentRecord{}, gerror.Wrap(err, "查询 Agent 失败")
	}
	return agentFromEntity(e), nil
}

// UpdateAgentStatus 只更新在线状态与最后心跳时间，供心跳高频调用使用。
// 单独拆出来是为了避免心跳每次都走完整 Upsert（会重写所有字段）。
func (d *DB) UpdateAgentStatus(ctx context.Context, id, status string, lastSeen int64) error {
	if _, err := d.gdb.Model(dao.Agents.Table()).Ctx(ctx).
		Where(dao.Agents.Columns().Id, id).
		Data(do.Agents{
			Status:    status,
			LastSeen:  lastSeen,
			UpdatedAt: lastSeen,
		}).
		Update(); err != nil {
		return gerror.Wrap(err, "更新 Agent 状态失败")
	}
	return nil
}

// parseLabels 解析标签 JSON。脏数据不应让整个列表接口失败，
// 因此解析失败时降级为空标签并继续。
func parseLabels(raw string) map[string]string {
	out := map[string]string{}
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}
	}
	if out == nil {
		out = map[string]string{}
	}
	return out
}
