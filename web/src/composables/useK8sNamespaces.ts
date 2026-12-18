import { computed, ref, watch, type Ref } from 'vue'
import { getK8sSummary } from '@/api/k8s'
import type { K8sClusterSummary } from '@/types/k8s'

/**
 * 共享的 K8s 命名空间下拉与集群摘要 composable，供各 K8s 页面复用。
 */
export function useK8sNamespaces(agentId: Ref<string>) {
  const summary = ref<K8sClusterSummary | null>(null)
  const namespace = ref<string>('') // 空串表示「全部命名空间」
  const loadingSummary = ref(false)

  const namespaceOptions = computed(() => [
    { label: '全部命名空间', value: '' },
    ...(summary.value?.namespaces ?? []).map((ns) => ({ label: ns, value: ns }))
  ])

  async function loadSummary(): Promise<void> {
    if (!agentId.value) return
    loadingSummary.value = true
    try {
      summary.value = await getK8sSummary(agentId.value)
    } catch {
      summary.value = null
    } finally {
      loadingSummary.value = false
    }
  }

  watch(agentId, () => {
    namespace.value = ''
    void loadSummary()
  }, { immediate: true })

  return {
    summary,
    namespace,
    namespaceOptions,
    loadingSummary,
    loadSummary
  }
}
