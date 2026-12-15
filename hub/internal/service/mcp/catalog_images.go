package mcp

import "net/http"

const (
	catalogAgentImages = catalogAgent + "/images"
	catalogImageTasks  = "/api/image-tasks"
	catalogImageTask   = catalogImageTasks + "/{taskID}"
)

func catalogImages() []Tool {
	return []Tool{
		catalogTool("list_images", "列出指定服务器的本地镜像、标签及镜像 ID。", http.MethodGet, catalogAgentImages, true, false, nil, nil, catalogAgentID()),
		catalogTool("delete_image", "删除服务器上的本地镜像或标签；强制删除可能移除多个标签，后续重建或回滚可能需要重新拉取。", http.MethodDelete, catalogAgentImages+"/{imageID}", false, true, []string{"force"}, nil,
			catalogAgentID(), catalogString("imageID", "镜像 ID，从 arkade_list_images 取得。", true, 1, 0), catalogBool("force", "是否强制删除镜像；默认关闭。")),
		catalogTool("pull_image", "启动从镜像仓库拉取镜像的任务；会消耗网络和磁盘，可能更新本地同名标签，不会重启容器。用 arkade_get_image_task 查询进度。", http.MethodPost, catalogAgentImages+"/pull", false, false, nil, nil,
			catalogAgentID(), catalogString("reference", "镜像引用，例如 registry.example.com/team/app:tag；最多 512 字节。", true, 1, 512)),
		catalogTool("get_image_task", "查询镜像拉取任务的执行进度与状态。", http.MethodGet, catalogImageTask, true, false, nil, nil,
			catalogString("taskID", "镜像任务的 id，从 arkade_pull_image 返回结果取得。", true, 1, 0)),
	}
}
