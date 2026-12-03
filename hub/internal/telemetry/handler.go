package telemetry

import (
	"context"
	"log/slog"
	"slices"
	"sync/atomic"
)

// otelLogSink 表示当前生效的 OTLP 日志接收端及其最低上报级别。
type otelLogSink struct {
	handler slog.Handler
	level   slog.Level
}

// sharedSink 保存所有派生子 Handler 共享的原子 OTLP 接收端指针。
//
// 为什么必须共享指针：Hub 在启动早期就会通过 logger.With(...) 为各子模块
// 创建派生 *slog.Logger。如果只在根 Handler 上替换，旧的子 Logger 在页面热开启
// OTLP 后依然不会上报。通过共享 atomic.Pointer 并在每个派生节点记录其
// attrs/groups，运行时热切换能瞬间覆盖全进程所有 Logger。
type sharedSink struct {
	ptr atomic.Pointer[otelLogSink]
}

// handlerStep 记录一次 WithAttrs 或 WithGroup 操作，供热切换后按原序重放到新 sink。
type handlerStep struct {
	group string
	attrs []slog.Attr
}

// DynamicHandler 是双路分发 slog.Handler：
//   - 本地 base Handler 始终启用（stdout 运维日志永不丢失）；
//   - OTLP 远端接收端支持运行时原子开启、替换与关闭。
type DynamicHandler struct {
	base   slog.Handler
	shared *sharedSink
	steps  []handlerStep
}

// NewDynamicHandler 构造包裹本地基础 Handler 的动态分发器。
func NewDynamicHandler(base slog.Handler) *DynamicHandler {
	if base == nil {
		base = slog.Default().Handler()
	}
	return &DynamicHandler{
		base:   base,
		shared: &sharedSink{},
	}
}

// LocalLogger 返回只写本地 base Handler 的日志器，绝不经过 OTLP 远端通道。
//
// 关键用途：记录 OTel SDK 自身的导出错误或热切换提示，防止导出失败时再次触发
// OTLP 上报导致无限递归日志风暴。
func (h *DynamicHandler) LocalLogger() *slog.Logger {
	return slog.New(h.base)
}

// SetRemote 原子切换 OTLP 日志接收端；传入 nil 表示关闭远端日志上报。
func (h *DynamicHandler) SetRemote(handler slog.Handler, minLevel slog.Level) {
	if handler == nil {
		h.shared.ptr.Store(nil)
		return
	}
	h.shared.ptr.Store(&otelLogSink{
		handler: handler,
		level:   minLevel,
	})
}

// Enabled 只要本地或远端任意一路需要该级别即返回 true。
func (h *DynamicHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.base.Enabled(ctx, level) {
		return true
	}
	if sink := h.shared.ptr.Load(); sink != nil && level >= sink.level {
		return sink.handler.Enabled(ctx, level)
	}
	return false
}

// Handle 将日志分发给本地 base 与当前激活的 OTLP sink。
// 远端上报失败绝不覆盖本地日志结果，也不中断业务调用。
func (h *DynamicHandler) Handle(ctx context.Context, r slog.Record) error {
	var localErr error
	if h.base.Enabled(ctx, r.Level) {
		localErr = h.base.Handle(ctx, r.Clone())
	}
	if sink := h.shared.ptr.Load(); sink != nil && r.Level >= sink.level {
		remote := h.decorate(sink.handler)
		if remote.Enabled(ctx, r.Level) {
			_ = remote.Handle(ctx, r.Clone())
		}
	}
	return localErr
}

// WithAttrs 派生携带固定属性的子 Handler，同时保留对共享远端指针的引用。
func (h *DynamicHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	nextSteps := make([]handlerStep, len(h.steps)+1)
	copy(nextSteps, h.steps)
	nextSteps[len(h.steps)] = handlerStep{attrs: slices.Clone(attrs)}
	return &DynamicHandler{
		base:   h.base.WithAttrs(attrs),
		shared: h.shared,
		steps:  nextSteps,
	}
}

// WithGroup 派生携带分组前缀的子 Handler，同时保留对共享远端指针的引用。
func (h *DynamicHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	nextSteps := make([]handlerStep, len(h.steps)+1)
	copy(nextSteps, h.steps)
	nextSteps[len(h.steps)] = handlerStep{group: name}
	return &DynamicHandler{
		base:   h.base.WithGroup(name),
		shared: h.shared,
		steps:  nextSteps,
	}
}

func (h *DynamicHandler) decorate(target slog.Handler) slog.Handler {
	cur := target
	for _, s := range h.steps {
		if s.group != "" {
			cur = cur.WithGroup(s.group)
		} else if len(s.attrs) > 0 {
			cur = cur.WithAttrs(s.attrs)
		}
	}
	return cur
}
