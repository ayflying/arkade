package agentlink

import (
	"context"

	"arkade/protocol/envelope"
)

func callK8s[Res any](o *Ops, ctx context.Context, agentID, method string, payload any) (Res, *ConnError) {
	var out Res
	raw, cerr := o.reg.Call(ctx, agentID, method, payload)
	if cerr != nil {
		return out, cerr
	}
	if err := decodeInto(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

func (o *Ops) K8sClusterSummary(ctx context.Context, agentID string) (envelope.K8sClusterSummary, *ConnError) {
	return callK8s[envelope.K8sClusterSummary](o, ctx, agentID, envelope.MethodK8sClusterSummary, nil)
}

func (o *Ops) K8sListNodes(ctx context.Context, agentID string) (envelope.K8sNodeListResult, *ConnError) {
	return callK8s[envelope.K8sNodeListResult](o, ctx, agentID, envelope.MethodK8sNodeList, nil)
}

func (o *Ops) K8sCordonNode(ctx context.Context, agentID string, p envelope.K8sNodeCordonPayload) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sNodeCordon, p)
}

func (o *Ops) K8sDrainNode(ctx context.Context, agentID string, p envelope.K8sNodeDrainPayload) (envelope.K8sNodeDrainResult, *ConnError) {
	return callK8s[envelope.K8sNodeDrainResult](o, ctx, agentID, envelope.MethodK8sNodeDrain, p)
}

func (o *Ops) K8sDeleteNode(ctx context.Context, agentID string, ref envelope.K8sNodeRef) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sNodeDelete, ref)
}

func (o *Ops) K8sUpdateNodeLabels(ctx context.Context, agentID string, p envelope.K8sNodeLabelsPayload) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sNodeLabels, p)
}

func (o *Ops) K8sListWorkloads(ctx context.Context, agentID, namespace string) (envelope.K8sWorkloadListResult, *ConnError) {
	return callK8s[envelope.K8sWorkloadListResult](o, ctx, agentID, envelope.MethodK8sWorkloadList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sGetWorkload(ctx context.Context, agentID string, ref envelope.K8sWorkloadRef) (envelope.K8sWorkloadDetail, *ConnError) {
	return callK8s[envelope.K8sWorkloadDetail](o, ctx, agentID, envelope.MethodK8sWorkloadGet, ref)
}

func (o *Ops) K8sScaleWorkload(ctx context.Context, agentID string, p envelope.K8sWorkloadScalePayload) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sWorkloadScale, p)
}

func (o *Ops) K8sRestartWorkload(ctx context.Context, agentID string, ref envelope.K8sWorkloadRef) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sWorkloadRestart, ref)
}

func (o *Ops) K8sSetWorkloadImage(ctx context.Context, agentID string, p envelope.K8sWorkloadSetImagePayload) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sWorkloadSetImage, p)
}

func (o *Ops) K8sListPods(ctx context.Context, agentID, namespace string) (envelope.K8sPodListResult, *ConnError) {
	return callK8s[envelope.K8sPodListResult](o, ctx, agentID, envelope.MethodK8sPodList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sGetPod(ctx context.Context, agentID string, ref envelope.K8sPodRef) (envelope.K8sPodDetail, *ConnError) {
	return callK8s[envelope.K8sPodDetail](o, ctx, agentID, envelope.MethodK8sPodGet, ref)
}

func (o *Ops) K8sPodLogs(ctx context.Context, agentID string, p envelope.K8sPodLogsPayload) (envelope.K8sPodLogsResult, *ConnError) {
	return callK8s[envelope.K8sPodLogsResult](o, ctx, agentID, envelope.MethodK8sPodLogs, p)
}

func (o *Ops) K8sDeletePod(ctx context.Context, agentID string, ref envelope.K8sPodRef) (envelope.K8sActionResult, *ConnError) {
	return callK8s[envelope.K8sActionResult](o, ctx, agentID, envelope.MethodK8sPodDelete, ref)
}

func (o *Ops) K8sExecPod(ctx context.Context, agentID string, p envelope.K8sPodExecPayload) (envelope.K8sPodExecResult, *ConnError) {
	return callK8s[envelope.K8sPodExecResult](o, ctx, agentID, envelope.MethodK8sPodExec, p)
}

func (o *Ops) K8sOpenPodTerminal(ctx context.Context, agentID string, p envelope.K8sPodTerminalOpenPayload) (envelope.ContainerTerminalOpenResult, *ConnError) {
	return callK8s[envelope.ContainerTerminalOpenResult](o, ctx, agentID, envelope.MethodK8sPodTerminalOpen, p)
}

func (o *Ops) K8sListServices(ctx context.Context, agentID, namespace string) (envelope.K8sServiceListResult, *ConnError) {
	return callK8s[envelope.K8sServiceListResult](o, ctx, agentID, envelope.MethodK8sServiceList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sListIngresses(ctx context.Context, agentID, namespace string) (envelope.K8sIngressListResult, *ConnError) {
	return callK8s[envelope.K8sIngressListResult](o, ctx, agentID, envelope.MethodK8sIngressList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sListConfigMaps(ctx context.Context, agentID, namespace string) (envelope.K8sConfigMapListResult, *ConnError) {
	return callK8s[envelope.K8sConfigMapListResult](o, ctx, agentID, envelope.MethodK8sConfigMapList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sGetConfigMap(ctx context.Context, agentID, namespace, name string) (envelope.K8sConfigMapDetail, *ConnError) {
	return callK8s[envelope.K8sConfigMapDetail](o, ctx, agentID, envelope.MethodK8sConfigMapGet, envelope.K8sPodRef{Namespace: namespace, Name: name})
}

func (o *Ops) K8sListSecrets(ctx context.Context, agentID, namespace string) (envelope.K8sSecretListResult, *ConnError) {
	return callK8s[envelope.K8sSecretListResult](o, ctx, agentID, envelope.MethodK8sSecretList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sGetSecret(ctx context.Context, agentID, namespace, name string) (envelope.K8sSecretDetail, *ConnError) {
	return callK8s[envelope.K8sSecretDetail](o, ctx, agentID, envelope.MethodK8sSecretGet, envelope.K8sPodRef{Namespace: namespace, Name: name})
}

func (o *Ops) K8sListPVCs(ctx context.Context, agentID, namespace string) (envelope.K8sPVCListResult, *ConnError) {
	return callK8s[envelope.K8sPVCListResult](o, ctx, agentID, envelope.MethodK8sPVCList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sListEvents(ctx context.Context, agentID, namespace string) (envelope.K8sEventListResult, *ConnError) {
	return callK8s[envelope.K8sEventListResult](o, ctx, agentID, envelope.MethodK8sEventList, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sApply(ctx context.Context, agentID string, p envelope.K8sApplyPayload) (envelope.K8sApplyResult, *ConnError) {
	return callK8s[envelope.K8sApplyResult](o, ctx, agentID, envelope.MethodK8sApply, p)
}

func (o *Ops) K8sStackResources(ctx context.Context, agentID string, q envelope.K8sStackQuery) (envelope.K8sStackResourcesResult, *ConnError) {
	return callK8s[envelope.K8sStackResourcesResult](o, ctx, agentID, envelope.MethodK8sStackResources, q)
}

func (o *Ops) K8sStackDelete(ctx context.Context, agentID string, q envelope.K8sStackQuery) (envelope.K8sStackDeleteResult, *ConnError) {
	return callK8s[envelope.K8sStackDeleteResult](o, ctx, agentID, envelope.MethodK8sStackDelete, q)
}

func (o *Ops) K8sAdoptCandidates(ctx context.Context, agentID, namespace string) (envelope.K8sAdoptCandidatesResult, *ConnError) {
	return callK8s[envelope.K8sAdoptCandidatesResult](o, ctx, agentID, envelope.MethodK8sAdoptCandidates, envelope.K8sNamespaceQuery{Namespace: namespace})
}

func (o *Ops) K8sAdoptPreview(ctx context.Context, agentID string, p envelope.K8sAdoptExportPayload) (envelope.K8sAdoptPreviewResult, *ConnError) {
	return callK8s[envelope.K8sAdoptPreviewResult](o, ctx, agentID, envelope.MethodK8sAdoptPreview, p)
}

func (o *Ops) K8sAdoptLabel(ctx context.Context, agentID string, p envelope.K8sAdoptLabelPayload) (envelope.K8sApplyResult, *ConnError) {
	return callK8s[envelope.K8sApplyResult](o, ctx, agentID, envelope.MethodK8sAdoptLabel, p)
}
