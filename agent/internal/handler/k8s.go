package handler

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"arkade/agent/internal/k8s"
	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

// registerK8sHandlers 在运行时支持 KubernetesRuntime 时注册全部 k8s.* 协议方法。
// Docker / Podman 运行时不实现该接口，因此完全不会注册或上报这些能力。
func registerK8sHandlers(reg *Registry, rt runtime.Runtime) {
	krt, ok := rt.(runtime.KubernetesRuntime)
	if !ok || krt.K8sClient() == nil {
		return
	}
	c := krt.K8sClient()

	reg.Register(envelope.MethodK8sClusterSummary, func(ctx context.Context, _ []byte) (any, error) {
		res, err := c.ClusterSummary(ctx)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sNodeList, func(ctx context.Context, _ []byte) (any, error) {
		res, err := c.ListNodes(ctx)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sNodeCordon, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sNodeCordonPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Name) == "" {
			return nil, badRequestf("name 不能为空")
		}
		res, err := c.CordonNode(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sNodeDrain, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sNodeDrainPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Name) == "" {
			return nil, badRequestf("name 不能为空")
		}
		res, err := c.DrainNode(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sNodeDelete, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sNodeRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Name) == "" {
			return nil, badRequestf("name 不能为空")
		}
		res, err := c.DeleteNode(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sNodeLabels, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sNodeLabelsPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Name) == "" || len(req.Labels) == 0 {
			return nil, badRequestf("name 与 labels 不能为空")
		}
		res, err := c.UpdateNodeLabels(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sWorkloadList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListWorkloads(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sWorkloadGet, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sWorkloadRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Kind == "" || req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("kind、namespace 与 name 不能为空")
		}
		res, err := c.GetWorkload(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sWorkloadScale, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sWorkloadScalePayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Kind == "" || req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("kind、namespace 与 name 不能为空")
		}
		res, err := c.ScaleWorkload(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sWorkloadRestart, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sWorkloadRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Kind == "" || req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("kind、namespace 与 name 不能为空")
		}
		res, err := c.RestartWorkload(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sWorkloadSetImage, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sWorkloadSetImagePayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Kind == "" || req.Namespace == "" || req.Name == "" || strings.TrimSpace(req.Image) == "" {
			return nil, badRequestf("kind、namespace、name 与 image 不能为空")
		}
		res, err := c.SetWorkloadImage(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sPodList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListPods(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sPodGet, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sPodRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("namespace 与 name 不能为空")
		}
		res, err := c.GetPod(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sPodLogs, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sPodLogsPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("namespace 与 name 不能为空")
		}
		res, err := c.PodLogs(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sPodDelete, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sPodRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("namespace 与 name 不能为空")
		}
		res, err := c.DeletePod(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sPodExec, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sPodExecPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Namespace == "" || req.Name == "" || len(req.Command) == 0 {
			return nil, badRequestf("namespace、name 与 command 不能为空")
		}
		res, err := c.ExecPod(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sServiceList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListServices(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sIngressList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListIngresses(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sConfigMapList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListConfigMaps(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sConfigMapGet, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sPodRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("namespace 与 name 不能为空")
		}
		res, err := c.GetConfigMap(ctx, req.Namespace, req.Name)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sSecretList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListSecrets(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sSecretGet, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sPodRef
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if req.Namespace == "" || req.Name == "" {
			return nil, badRequestf("namespace 与 name 不能为空")
		}
		res, err := c.GetSecret(ctx, req.Namespace, req.Name)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sPVCList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListPVCs(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sEventList, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListEvents(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sApply, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sApplyPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Content) == "" {
			return nil, badRequestf("YAML 清单内容不能为空")
		}
		res, err := c.ApplyYAML(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sStackResources, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sStackQuery
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.StackName) == "" {
			return nil, badRequestf("stack_name 不能为空")
		}
		res, err := c.ListStackResources(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sStackDelete, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sStackQuery
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.StackName) == "" && strings.TrimSpace(req.Content) == "" {
			return nil, badRequestf("stack_name 与 content 不能同时为空")
		}
		res, err := c.DeleteStackResources(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sAdoptCandidates, func(ctx context.Context, payload []byte) (any, error) {
		ns, err := decodeK8sNamespace(payload)
		if err != nil {
			return nil, err
		}
		res, kerr := c.ListAdoptCandidates(ctx, ns)
		return res, translateK8sError(kerr)
	})
	reg.Register(envelope.MethodK8sAdoptPreview, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sAdoptExportPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if len(req.Resources) == 0 {
			return nil, badRequestf("resources 不能为空")
		}
		res, err := c.PreviewAdoptYAML(ctx, req)
		return res, translateK8sError(err)
	})
	reg.Register(envelope.MethodK8sAdoptLabel, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.K8sAdoptLabelPayload
		if err := decodeJSONRequired(payload, &req); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.StackName) == "" || len(req.Resources) == 0 {
			return nil, badRequestf("stack_name 与 resources 不能为空")
		}
		res, err := c.LabelAdoptedResources(ctx, req)
		return res, translateK8sError(err)
	})
	// Kubernetes / K3s 自更新：通过识别当前 Pod 所属 Deployment/StatefulSet/DaemonSet 并写入重启注解触发滚动更新。
	reg.Register(envelope.MethodSelfUpdate, func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.SelfUpdatePayload
		if err := decodePayloadInto(payload, &req); err != nil {
			return nil, badRequestf("自更新载荷无效")
		}
		requestID := strings.TrimSpace(req.RequestID)
		if req.Probe {
			if requestID != "" || req.Managed != nil || req.Force {
				return nil, badRequestf("探测不能携带更新请求 ID、强制参数或纳管配置")
			}
		} else if requestID == "" {
			return nil, badRequestf("request_id 不能为空")
		}
		if req.Managed != nil {
			return nil, envelope.NewError(envelope.CodeUnsupported, "Kubernetes 运行时不支持 Docker 纳管配置自更新")
		}
		res, err := c.SelfUpdate(ctx, req)
		return res, translateK8sError(err)
	})
}

func decodeK8sNamespace(payload []byte) (string, error) {
	if len(payload) == 0 || string(payload) == "null" {
		return "", nil
	}
	var q envelope.K8sNamespaceQuery
	if err := json.Unmarshal(payload, &q); err != nil {
		return "", badRequestf("载荷格式错误: %v", err)
	}
	return strings.TrimSpace(q.Namespace), nil
}

func decodeJSONRequired(payload []byte, out any) error {
	if len(payload) == 0 || string(payload) == "null" {
		return badRequestf("缺少请求载荷")
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return badRequestf("载荷格式错误: %v", err)
	}
	return nil
}

func translateK8sError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, k8s.ErrNotFound):
		return envelope.NewError(envelope.CodeNotFound, err.Error())
	case errors.Is(err, k8s.ErrForbidden):
		return envelope.NewError(envelope.CodeForbidden, err.Error())
	case errors.Is(err, k8s.ErrConflict):
		return envelope.NewError(envelope.CodeConflict, err.Error())
	case errors.Is(err, k8s.ErrBadRequest):
		return envelope.NewError(envelope.CodeBadRequest, err.Error())
	default:
		return envelope.NewError(envelope.CodeRuntimeFailed, err.Error())
	}
}
