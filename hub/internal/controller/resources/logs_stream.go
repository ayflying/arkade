package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	api "arkade/hub/api/resources/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"github.com/gogf/gf/v2/net/ghttp"
)

const (
	logStreamPollInterval = 2 * time.Second
	logStreamPingInterval = 15 * time.Second
	logStreamMaxDuration  = 30 * time.Minute
)

// ContainerLogsStream 通过 SSE（text/event-stream）持续向浏览器推送容器增量日志。
//
// 设计原则：
//   - 首帧在切入 SSE 响应头前同步拉取，确保离线/403/404 返回标准 JSON 错误码；
//   - 后续按 2 秒周期拉取最新尾部窗口并只推送真正新增的行（diffAppendedLogLines），
//     兼容所有历史版本 Agent 且不占用独立控制通道流槽位；
//   - 单条流最长存活 30 分钟，防止被遗忘的浏览器标签页永久占用连接。
func (c *Controller) ContainerLogsStream(ctx context.Context, req *api.ContainerLogsStreamReq) (*api.ContainerLogsStreamRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	tail, err := parseTail(req.Tail)
	if err != nil {
		return nil, controller.Failure("bad_request", "tail 必须是 1 到 2000 之间的整数")
	}
	first, cerr := c.deps.Ops.Logs(ctx, req.AgentID, req.ContainerID, tail)
	if cerr != nil {
		return nil, controller.ConnectionError(cerr)
	}

	r := ghttp.RequestFromCtx(ctx)
	if r == nil {
		return nil, controller.ErrInternal
	}
	w := r.Response.RawWriter()
	flusher, _ := w.(http.Flusher)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	prev := first.Lines
	if prev == nil {
		prev = []string{}
	}
	writeSSEEvent(w, flusher, "snapshot", map[string]any{
		"lines":     prev,
		"truncated": first.Truncated,
	})

	streamCtx, cancel := context.WithTimeout(r.Context(), logStreamMaxDuration)
	defer cancel()

	pollTicker := time.NewTicker(logStreamPollInterval)
	defer pollTicker.Stop()
	pingTicker := time.NewTicker(logStreamPingInterval)
	defer pingTicker.Stop()

	for {
		select {
		case <-streamCtx.Done():
			r.ExitAll()
			return &api.ContainerLogsStreamRes{}, nil
		case <-pingTicker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		case <-pollTicker.C:
			callCtx, callCancel := context.WithTimeout(streamCtx, 10*time.Second)
			next, lerr := c.deps.Ops.Logs(callCtx, req.AgentID, req.ContainerID, tail)
			callCancel()
			if lerr != nil {
				if streamCtx.Err() == nil {
					writeSSEEvent(w, flusher, "error", map[string]any{
						"message": lerr.Message,
					})
				}
				r.ExitAll()
				return &api.ContainerLogsStreamRes{}, nil
			}
			curr := next.Lines
			if curr == nil {
				curr = []string{}
			}
			delta := diffAppendedLogLines(prev, curr)
			prev = curr
			if len(delta) > 0 {
				writeSSEEvent(w, flusher, "append", map[string]any{
					"lines": delta,
				})
			}
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, event string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
	if flusher != nil {
		flusher.Flush()
	}
}

// diffAppendedLogLines 计算两个滚动尾部日志窗口之间真正新增的行。
//
// 寻找 prev 的最长后缀，使其与 curr 的等长前缀逐行相等；curr 剩余尾部即为新增行。
// 当日志完全滚动超出窗口（无公共重叠）时，返回 curr 全部内容避免漏行。
func diffAppendedLogLines(prev, curr []string) []string {
	if len(curr) == 0 {
		return nil
	}
	if len(prev) == 0 {
		out := make([]string, len(curr))
		copy(out, curr)
		return out
	}
	maxOverlap := len(prev)
	if len(curr) < maxOverlap {
		maxOverlap = len(curr)
	}
	for overlap := maxOverlap; overlap > 0; overlap-- {
		pStart := len(prev) - overlap
		match := true
		for i := 0; i < overlap; i++ {
			if prev[pStart+i] != curr[i] {
				match = false
				break
			}
		}
		if match {
			if overlap == len(curr) {
				return nil
			}
			out := make([]string, len(curr)-overlap)
			copy(out, curr[overlap:])
			return out
		}
	}
	out := make([]string, len(curr))
	copy(out, curr)
	return out
}
