package envelope

import (
	"fmt"
	"regexp"
	"strings"
)

var k8sPinnedVersionTagPattern = regexp.MustCompile(`^v?\d+\.\d+`)

// CheckK8sSelfUpdateImage 校验 Kubernetes/K3s Agent 工作负载镜像与拉取策略是否支持滚动自更新。
// 返回空串表示允许更新；非空串为直接呈现给管理员的中文阻塞原因。
func CheckK8sSelfUpdateImage(image, pullPolicy string) string {
	img := strings.TrimSpace(image)
	if img == "" {
		return "当前 Agent 工作负载未声明镜像地址，无法自动滚动更新"
	}
	if strings.Contains(img, "@") {
		return fmt.Sprintf("当前 Agent 工作负载锁定了固定镜像摘要（%s），滚动重启不会切换版本；如需在线自更新，请改为 :latest 镜像标签或在工作负载页直接修改镜像", img)
	}
	tag := k8sImageTagOf(img)
	if tag != "" && !strings.EqualFold(tag, "latest") && k8sPinnedVersionTagPattern.MatchString(tag) {
		return fmt.Sprintf("当前 Agent 工作负载锁定了固定版本标签（%s），滚动重启不会切换版本；如需在线自更新，请改为 :latest 镜像标签或在工作负载页直接修改镜像", img)
	}
	switch k8sEffectiveImagePullPolicy(tag, pullPolicy) {
	case "Never":
		return "当前 Agent 工作负载的 imagePullPolicy 为 Never，不会从镜像仓库拉取新版本；请改为 Always 后再更新"
	case "IfNotPresent":
		return "当前 Agent 工作负载的 imagePullPolicy 为 IfNotPresent，滚动重启不会重新拉取同名标签镜像；请改为 Always 后再更新"
	default:
		return ""
	}
}

func k8sImageTagOf(image string) string {
	lastSlash := strings.LastIndex(image, "/")
	lastColon := strings.LastIndex(image, ":")
	if lastColon <= lastSlash {
		return ""
	}
	return strings.TrimSpace(image[lastColon+1:])
}

func k8sEffectiveImagePullPolicy(tag, rawPolicy string) string {
	switch strings.TrimSpace(rawPolicy) {
	case "Always", "IfNotPresent", "Never":
		return strings.TrimSpace(rawPolicy)
	default:
		// 遵循 Kubernetes 默认规则：无标签或 :latest 默认 Always，其它标签默认 IfNotPresent。
		if tag == "" || strings.EqualFold(tag, "latest") {
			return "Always"
		}
		return "IfNotPresent"
	}
}
