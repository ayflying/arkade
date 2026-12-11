package httpx

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

// hostMetricsWriteInterval 限制每台服务器落盘宿主机小时桶的最小间隔（60 秒）。
// 心跳每 15-30 秒到达一次；每分钟最多写库一次既能保证每小时约 60 次采样均值足够平滑，
// 又能避免多机集群心跳给数据库带来无谓写放大。
const hostMetricsWriteInterval = 60 * time.Second

type hostMetricsRecorder struct {
	db  *store.DB
	log *slog.Logger

	mu          sync.Mutex
	lastWritten map[string]time.Time
}

func newHostMetricsRecorder(db *store.DB, log *slog.Logger) *hostMetricsRecorder {
	return &hostMetricsRecorder{
		db:          db,
		log:         log,
		lastWritten: make(map[string]time.Time),
	}
}

// Record 在节流窗口外将一次宿主机心跳指标并入当前小时桶；写库失败只记警告不阻断心跳。
func (r *hostMetricsRecorder) Record(ctx context.Context, agentID string, metrics *envelope.HostMetrics, now time.Time) {
	if r == nil || r.db == nil || agentID == "" || metrics == nil {
		return
	}
	r.mu.Lock()
	if prev, ok := r.lastWritten[agentID]; ok && now.Sub(prev) < hostMetricsWriteInterval {
		r.mu.Unlock()
		return
	}
	r.lastWritten[agentID] = now
	r.mu.Unlock()

	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := r.db.RecordHostMetricSample(writeCtx, agentID, now.Unix(), metrics); err != nil {
		// 写失败时释放节流槽，允许下次心跳重试。
		r.mu.Lock()
		if cur, ok := r.lastWritten[agentID]; ok && cur.Equal(now) {
			delete(r.lastWritten, agentID)
		}
		r.mu.Unlock()
		if r.log != nil && ctx.Err() == nil {
			r.log.Warn("记录宿主机每小时监控采样失败", "agent_id", agentID, "err", err)
		}
	}
}
