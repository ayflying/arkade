package migrate

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

var ErrHelperCleanup = errors.New("迁移临时容器清理失败，临时归档已保留，请检查引擎后重试清理")

// runArchiveHelper 用一个临时容器执行归档命令。
//
// ============================ 为什么用 stdio 而不是挂目录 ============================
// Agent 可能跑在容器里：它看到的路径（/opt/arkade/agent/...）在宿主机上
// 不存在。若把该路径用 -v 挂给引擎，引擎会在宿主机新建目录、写入归档，
// 而 Agent 读到的是空目录——备份"成功"但文件丢在宿主机别处。
// 改成把归档字节接到容器的 stdin / stdout，路径解释只发生在 Agent 侧，
// 容器内与裸机两种部署都正确。
//
// in 为 nil 时只接管 stdout（导出）；非 nil 时同时接管 stdin（导入），
// 并因此加上 -i，否则容器内的 tar 读不到数据。
func runArchiveHelper(ctx context.Context, e Engine, in io.Reader, out io.Writer, args ...string) (err error) {
	token := newExportID()
	name := "arkade-migrate-" + token
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		owner, inspectErr := e.Output(cleanup, "inspect", "--format", `{{index .Config.Labels "io.arkade.migration.owner"}}`, name)
		if inspectErr == nil {
			if strings.TrimSpace(string(owner)) != token {
				err = errors.Join(err, ErrHelperCleanup)
				return
			}
			if _, removeErr := e.Output(cleanup, "rm", "-f", name); removeErr == nil {
				return
			}
		}
		names, listErr := e.Output(cleanup, "ps", "-a", "--filter", "name=^/"+name+"$", "--format", "{{.Names}}")
		if listErr == nil && strings.TrimSpace(string(names)) == "" {
			return
		}
		err = errors.Join(err, ErrHelperCleanup)
	}()
	full := []string{"run", "--rm", "--network", "none", "--name", name, "--label", importOwnerLabel + "=" + token}
	if in != nil {
		// 不解包就没有 stdin 需求；只有导入需要 -i。
		full = append(full, "-i")
	}
	return e.Stream(ctx, in, out, append(full, args...)...)
}
