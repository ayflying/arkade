package compose

// backup_volumes.go 负责编排项目的数据卷发现、未追踪卷识别与流式卷归档。
//
// 卷归档统一复用 migrate.ArchiveVolumeToFile（stdio 直通 + --network none +
// --entrypoint tar + 临时容器归属清理），彻底消除与迁移路径的重复实现。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"arkade/agent/internal/compose/migrate"
	"gopkg.in/yaml.v3"
)

// labelComposeProjectVolume 是 docker compose 打在卷上的逻辑名标签。
//
// 实际标签集合（已通过真实 docker compose v2 验证）：
//
//	com.docker.compose.project        项目名
//	com.docker.compose.volume         卷在 compose.yml 里的逻辑名（如 data）
//	com.docker.compose.config-hash    配置哈希
const labelComposeProjectVolume = "com.docker.compose.volume"

// projectVolume 描述一个属于本项目的数据卷。
type projectVolume struct {
	// Name 是引擎里真实的卷名（挂载时用的就是它）。
	Name string
	// Logical 是 compose.yml 里的逻辑名；拿不到时为空。
	Logical string
	// Source 说明这个卷是怎么被发现的，仅用于日志与排查。
	Source string
}

// backupVolumes 复用 migrate.ArchiveVolumeToFile 将项目的所有命名卷流式打包到 destDir。
//
// 返回值 explicit 是"因改用 label 过滤才被发现"的显式命名卷；
// archives 记录「真实卷名 → 归档文件名」，写入 backup.json 供恢复时精确映射。
func (m *Manager) backupVolumes(ctx context.Context, project, destDir string) (backedUp []string, explicit []string, archives map[string]string, err error) {
	vols, err := m.listProjectVolumesDetailed(ctx, project)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(vols) == 0 {
		return nil, nil, nil, nil
	}

	helperImage := ""
	if m.helperImageResolver != nil {
		img, ierr := m.helperImageResolver(ctx)
		if ierr != nil {
			return nil, nil, nil, ierr
		}
		helperImage = img
	}

	engine := m.MigrationEngine()
	prefix := project + "_"
	var done, ext, failed []string
	archives = make(map[string]string, len(vols))
	ob := observerFrom(ctx)
	for _, v := range vols {
		tarName := "volume-" + sanitizeFileName(v.Name) + ".tar"
		tarPath := filepath.Join(destDir, tarName)
		displayImg := helperImage
		if displayImg == "" {
			displayImg = "alpine:3.20"
		}
		// 如实上报本次使用的引擎与卷打包参数（只含卷名与镜像，不含密钥）。
		ob.command([]string{
			m.runner.binary(), "run", "--rm", "--network", "none",
			"--entrypoint", "tar",
			"-v", v.Name + ":/from:ro",
			displayImg, "-cf", "-", "-C", "/from", ".",
		}, nil)

		if _, _, runErr := migrate.ArchiveVolumeToFile(ctx, engine, helperImage, v.Name, tarPath, 0); runErr != nil {
			failed = append(failed, fmt.Sprintf("%s(%s)", v.Name, truncate(runErr.Error())))
			ob.stage("卷备份失败: "+v.Name, nil)
			continue
		}
		ob.stage("已备份卷: "+v.Name, nil)
		done = append(done, v.Name)
		archives[v.Name] = tarName
		if !strings.HasPrefix(v.Name, prefix) {
			ext = append(ext, v.Name)
		}
	}
	if len(failed) > 0 {
		return done, ext, archives, fmt.Errorf("部分卷备份失败: %s", strings.Join(failed, "; "))
	}
	return done, ext, archives, nil
}

// listProjectVolumes 列出属于某编排项目的卷。
func (m *Manager) listProjectVolumes(ctx context.Context, project string) ([]string, error) {
	vols, err := m.listProjectVolumesDetailed(ctx, project)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(vols))
	for _, v := range vols {
		names = append(names, v.Name)
	}
	sort.Strings(names)
	return names, nil
}

// listProjectVolumesDetailed 是 listProjectVolumes 的带元数据版本。
//
// 先按 com.docker.compose.project 标签精确过滤（避免静默漏掉显式命名卷）；
// 只有在标签查询出错或无结果时，才回退到 <project>_ 前缀匹配。
func (m *Manager) listProjectVolumesDetailed(ctx context.Context, project string) ([]projectVolume, error) {
	if err := m.checkComposeAvailable(ctx); err != nil {
		return nil, err
	}

	byLabel, labelErr := m.listVolumesByLabel(ctx, project)
	if labelErr == nil && len(byLabel) > 0 {
		return byLabel, nil
	}

	byPrefix, prefixErr := m.listVolumesByPrefix(ctx, project)
	if labelErr != nil && prefixErr != nil {
		return nil, fmt.Errorf("列出数据卷失败（label 过滤：%v；前缀匹配：%v）", labelErr, prefixErr)
	}
	return byPrefix, nil
}

// parseVolumeLinesByLabel 解析 `volume ls --format "{{.Name}}\t{{.Label}}"` 的输出。
func parseVolumeLinesByLabel(out string) []projectVolume {
	var vols []projectVolume
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, logical := line, ""
		if i := strings.IndexByte(line, '\t'); i >= 0 {
			name = strings.TrimSpace(line[:i])
			logical = strings.TrimSpace(line[i+1:])
		}
		if name == "" {
			continue
		}
		vols = append(vols, projectVolume{Name: name, Logical: logical, Source: "label"})
	}
	vols = dedupeVolumes(vols)
	sort.Slice(vols, func(i, j int) bool { return vols[i].Name < vols[j].Name })
	return vols
}

// parseVolumeLinesByPrefix 用前缀约定从 `volume ls --format {{.Name}}` 的输出里筛选。
func parseVolumeLinesByPrefix(out, project string) []projectVolume {
	prefix := project + "_"
	var vols []projectVolume
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || !strings.HasPrefix(name, prefix) {
			continue
		}
		vols = append(vols, projectVolume{
			Name:    name,
			Logical: strings.TrimPrefix(name, prefix),
			Source:  "prefix",
		})
	}
	vols = dedupeVolumes(vols)
	sort.Slice(vols, func(i, j int) bool { return vols[i].Name < vols[j].Name })
	return vols
}

// listVolumesByLabel 用 compose 的项目标签精确列出卷。
func (m *Manager) listVolumesByLabel(ctx context.Context, project string) ([]projectVolume, error) {
	cmd := exec.CommandContext(ctx, m.runner.binary(), "volume", "ls",
		"--filter", labelComposeProject+"="+project,
		"--format", "{{.Name}}\t{{.Label \""+labelComposeProjectVolume+"\"}}")
	cmd.Env = m.runner.environ()
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseVolumeLinesByLabel(string(out)), nil
}

// listVolumesByPrefix 按 compose 的默认命名规则（<project>_<key>）匹配。
func (m *Manager) listVolumesByPrefix(ctx context.Context, project string) ([]projectVolume, error) {
	cmd := exec.CommandContext(ctx, m.runner.binary(), "volume", "ls", "--format", "{{.Name}}")
	cmd.Env = m.runner.environ()
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseVolumeLinesByPrefix(string(out), project), nil
}

// discoverUntrackedVolumes 从 compose 配置里找出未被本次备份覆盖的外部卷或显式命名卷。
func (m *Manager) discoverUntrackedVolumes(projectDir string, present map[string]struct{}) []string {
	cfgPath := filepath.Join(projectDir, composeFileName)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}

	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil || len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}

	var decls *yaml.Node
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value == "volumes" {
			decls = doc.Content[i+1]
			break
		}
	}
	if decls == nil || decls.Kind != yaml.MappingNode {
		return nil
	}

	var untracked []string
	for i := 0; i+1 < len(decls.Content); i += 2 {
		key := decls.Content[i].Value
		val := decls.Content[i+1]
		if val.Kind != yaml.MappingNode {
			continue
		}
		external := false
		explicitName := ""
		for j := 0; j+1 < len(val.Content); j += 2 {
			switch val.Content[j].Value {
			case "external":
				if val.Content[j+1].Kind == yaml.ScalarNode {
					external = strings.EqualFold(val.Content[j+1].Value, "true")
				} else if val.Content[j+1].Kind == yaml.MappingNode {
					external = true
				}
			case "name":
				if val.Content[j+1].Kind == yaml.ScalarNode {
					explicitName = strings.TrimSpace(val.Content[j+1].Value)
				}
			}
		}
		if external {
			untracked = append(untracked, fmt.Sprintf("%s（external: true，由外部管理，未备份）", key))
			continue
		}
		if explicitName == "" {
			continue
		}
		if _, ok := present[explicitName]; !ok {
			untracked = append(untracked,
				fmt.Sprintf("%s（显式命名 %s，未在本次备份中）", key, explicitName))
		}
	}
	sort.Strings(untracked)
	return untracked
}

func dedupeVolumes(vols []projectVolume) []projectVolume {
	if len(vols) <= 1 {
		return vols
	}
	seen := make(map[string]struct{}, len(vols))
	out := vols[:0]
	for _, v := range vols {
		if _, ok := seen[v.Name]; ok {
			continue
		}
		seen[v.Name] = struct{}{}
		out = append(out, v)
	}
	return out
}
