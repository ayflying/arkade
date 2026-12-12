package handler

// compose_source.go：compose.source 处理器。
//
// 只读：读回项目配置内容 + 哈希，**不执行 compose、不写工作区、不接管**。
// 接管动作全部由 Hub 负责（Hub 侧 Source → Preview → DB → Adopt）。
//
// ============================ 为什么这里还要再扫一次 ============================
//
// runtime 层只负责"安全地把文件读出来"，不懂 compose 语义。
// 而一份配置文件即使读得到，也可能含 env_file / build / 相对挂载
// 等导入后行为会变的写法。ScanImportSafety 就是判据。
//
// 在 Agent 侧**返回前**再过滤一次（而不是只让 Hub 判）：
//   - Hub 与 Agent 版本可能不同步，Agent 不能假设调用方会做这个检查；
//   - blocker 文案由我方固定生成（只含字段名与行号），
//     不会把用户配置里的标量值带进 Hub 数据库或日志。

import (
	"context"
	"errors"

	"arkade/agent/internal/compose"
	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

// newComposeSourceHandler 构造配置来源读取处理器。
func newComposeSourceHandler(rt runtime.Runtime) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		var p envelope.ComposeSourcePayload
		if err := decodePayloadInto(payload, &p); err != nil {
			return nil, err
		}
		name, nerr := compose.CleanNameForSource(p.Name)
		if nerr != nil {
			return nil, badRequestf("%v", nerr)
		}

		var data runtime.ComposeSourceData
		var err error
		if envCap, ok := rt.(runtime.ComposeSourceWithEnvRuntime); ok {
			if p.Raw {
				data, err = envCap.RunComposeSourceRawWithEnv(ctx, name)
			} else {
				data, err = envCap.RunComposeSourceWithEnv(ctx, name)
			}
		} else {
			cap, ok := rt.(runtime.ComposeSourceRuntime)
			if !ok {
				return nil, envelope.NewError(envelope.CodeUnsupported, "当前引擎不支持读取编排配置来源")
			}
			// raw 模式走独立入口：它会允许 helper 读 0600/0700 的配置，
			// 因此只用于用户显式发起的"查看/编辑"，自动接管永远走非 raw。
			sourceFn := cap.RunComposeSource
			if p.Raw {
				rawCap, rok := rt.(runtime.ComposeSourceRawRuntime)
				if !rok {
					return nil, envelope.NewError(envelope.CodeUnsupported, "当前引擎不支持原样读取编排配置")
				}
				sourceFn = rawCap.RunComposeSourceRaw
			}
			data.Content, err = sourceFn(ctx, name)
		}
		if err != nil {
			// 预期内的"这个项目当前不能接管"必须作为 blocker 如实返回，
			// 否则 Hub 只能显示"请检查版本/镜像/权限"这种通用提示，
			// 用户按它查一圈也找不到真正原因（多文件、标签缺失、软链…）。
			var blocked *runtime.SourceBlockerError
			if errors.As(err, &blocked) {
				return envelope.ComposeSourceResult{
					Name:     name,
					Blockers: []string{blocked.Reason},
				}, nil
			}
			return nil, translateSourceError(err)
		}

		out := envelope.ComposeSourceResult{Name: name}
		if data.Content != "" {
			// 哈希覆盖 compose 正文与同目录环境变量文件；无 env 时与旧版哈希完全一致。
			hash := compose.HashProject(data.Content, data.EnvContent)
			blockers := make([]string, 0, 2)
			// 仅在需要复制到 Arkade 工作区时才拦截相对路径；若宿主机原路径在 Agent 容器内
			// 同路径可读写，将原地直接纳管，基准目录不变，相对路径与 env_file 可正常保留。
			if !data.InPlaceAccessible {
				for _, b := range compose.ScanImportSafetyWithEnv(data.Content, data.EnvContent) {
					blockers = append(blockers, b.String())
				}
			}
			if data.EnvContent != "" {
				if verr := compose.ValidateEnvContent(data.EnvContent); verr != nil {
					blockers = append(blockers, "环境变量内容不合法："+verr.Error())
				}
			}

			if p.Raw {
				// raw：内容**总是**回传（用户要看/改的就是这份原文），
				// 扫描结果只作为"能不能直接导入"的提示附带返回。
				out.Content = data.Content
				out.EnvContent = data.EnvContent
				out.ConfigHash = hash
				out.Blockers = blockers
				return out, nil
			}

			if len(blockers) > 0 {
				// 非 raw（自动接管）：有阻塞时不回传内容也不回传 env，
				// 避免不能自动接管的敏感内容无谓上传。
				out.Blockers = blockers
				out.ConfigHash = hash
				return out, nil
			}
			out.Content = data.Content
			out.EnvContent = data.EnvContent
			out.ConfigHash = hash
		}
		return out, nil
	}
}

// translateSourceError 把 runtime 错误转成带协议码的中文错误。
//
// 走到这里的一定是**真正的故障**（引擎不可达、超时、忙、缺镜像），
// "项目不能接管"的预期原因已经在调用处转成 Blockers。
func translateSourceError(err error) error {
	switch {
	case errors.Is(err, runtime.ErrHelperImageMissing):
		// 用 dependency_missing 而不是 unsupported：这只是"这台机器还没拉那个镜像"，
		// 拉下来就能成功，Hub 的自动发现据此按可自愈故障退避重试；
		// 报成 unsupported 会被当成"运行时根本做不到"而永久放弃。
		//
		// 文案写"服务器"而不是"本机"：操作者在浏览器里管的是远端机器，
		// 说"本机"会让人以为要动自己的电脑。
		img := runtime.MissingHelperImageName(err)
		return envelope.NewError(envelope.CodeDependencyMissing,
			"服务器上缺少文件助手镜像 "+img+"，可在「镜像」页拉取，或在该服务器执行 docker pull "+img)
	case errors.Is(err, runtime.ErrHelperBusy):
		return envelope.NewError(envelope.CodeAgentBusy, "操作繁忙（同时最多 2 个），请稍后重试")
	case errors.Is(err, runtime.ErrComposeSourceUnavailable):
		// 兜底：若将来有新路径直接返回哨兵而非 SourceBlockerError，
		// 也不能落成"读取失败"，至少给出大类原因。
		return envelope.NewError(envelope.CodeNotFound, err.Error())
	case errors.Is(err, runtime.ErrComposeSourceUnsafePath):
		return envelope.NewError(envelope.CodeConflict, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return envelope.NewError(envelope.CodeTimeout, "读取编排配置超时")
	}
	return envelope.NewError(envelope.CodeRuntimeFailed, "读取编排配置失败")
}
