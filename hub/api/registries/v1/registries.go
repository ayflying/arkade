package v1

import (
	svc "arkade/hub/internal/service/registry"
	"github.com/gogf/gf/v2/frame/g"
)

type RegistryView = svc.View

// SaveBody 是创建与更新镜像仓库的 JSON 请求体。
type SaveBody struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	ServerAddress string `json:"server_address"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	ClearPassword bool   `json:"clear_password"`
	RewritePrefix string `json:"rewrite_prefix"`
	RewriteTarget string `json:"rewrite_target"`
	Enabled       bool   `json:"enabled"`
	Version       int64  `json:"version"`
}

type ListReq struct {
	g.Meta `path:"/api/settings/registries" method:"get" tags:"Settings"`
}

type ListRes struct {
	Registries []RegistryView `json:"registries"`
}

type CreateReq struct {
	g.Meta `path:"/api/settings/registries" method:"post" tags:"Settings"`
}

type UpdateReq struct {
	g.Meta     `path:"/api/settings/registries/{registryID}" method:"put" tags:"Settings"`
	RegistryID string `in:"path" json:"-"`
}

type SaveRes struct {
	Registry RegistryView `json:"registry"`
}

type DeleteReq struct {
	g.Meta     `path:"/api/settings/registries/{registryID}" method:"delete" tags:"Settings"`
	RegistryID string `in:"path" json:"-"`
}

type DeleteRes struct {
	Deleted bool `json:"deleted"`
}
