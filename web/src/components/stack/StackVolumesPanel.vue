<script setup lang="ts">
/**
 * 编排详情「存储卷」页签面板
 *
 * 列出归属当前编排的具名存储卷（按 compose 项目标签与容器引用精确筛选，
 * 不靠卷名前缀猜测），并在页签内直接嵌入 `VolumeFileBrowser` 进行文件浏览、
 * 编辑、上传、下载、新建、重命名与删除，同时提供跳转独立卷文件页的深链入口。
 */
import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NSpin, NTag } from 'naive-ui'
import { listVolumes } from '@/api/resources'
import VolumeFileBrowser from '@/components/volume/VolumeFileBrowser.vue'
import type { Container } from '@/types/container'
import type { VolumeInfo } from '@/types/resource'
import { filterStackVolumes, pickSelectedVolume } from './stackVolumesModel'

interface Props {
  agentId: string
  stackName: string
  containers: Container[]
  online: boolean
}

const props = defineProps<Props>()
const router = useRouter()

const allVolumes = shallowRef<VolumeInfo[]>([])
const loading = ref(false)
const loaded = ref(false)
const errorText = ref('')
const selectedVolume = ref('')
const browserRef = ref<InstanceType<typeof VolumeFileBrowser> | null>(null)

const stackVolumes = computed(() =>
  filterStackVolumes(allVolumes.value, props.stackName, props.containers)
)

const activeItem = computed(
  () => stackVolumes.value.find((item) => item.volume.name === selectedVolume.value) ?? null
)

watch(
  stackVolumes,
  (items) => {
    selectedVolume.value = pickSelectedVolume(items, selectedVolume.value)
  },
  { immediate: true }
)

// 换编排、离线或离开页签时丢弃迟到的卷列表响应，避免跨编排串数据
let seq = 0

async function loadVolumes(): Promise<void> {
  const mine = ++seq
  const agentId = props.agentId
  errorText.value = ''
  if (agentId === '' || !props.online) {
    allVolumes.value = []
    loading.value = false
    loaded.value = false
    return
  }
  loading.value = true
  try {
    const res = await listVolumes(agentId)
    if (mine !== seq) return
    allVolumes.value = res.volumes
    loaded.value = true
  } catch (err) {
    if (mine !== seq) return
    errorText.value = err instanceof Error ? err.message : '加载存储卷列表失败'
  } finally {
    if (mine === seq) loading.value = false
  }
}

async function handleRefresh(): Promise<void> {
  await loadVolumes()
  if (selectedVolume.value !== '') {
    await browserRef.value?.refresh()
  }
}

async function selectVolume(name: string): Promise<void> {
  if (name === selectedVolume.value) return
  if (browserRef.value !== null && !(await browserRef.value.confirmLeaveDirty())) return
  selectedVolume.value = name
}

function openStandalone(): void {
  if (props.agentId === '' || selectedVolume.value === '') return
  void router.push({
    name: 'agent-volume-files',
    params: { id: props.agentId, name: selectedVolume.value }
  })
}

async function confirmLeaveDirty(): Promise<boolean> {
  if (browserRef.value === null) return true
  return await browserRef.value.confirmLeaveDirty()
}

watch(
  () => [props.agentId, props.stackName, props.online] as const,
  () => {
    selectedVolume.value = ''
    void loadVolumes()
  },
  { immediate: true }
)

onScopeDispose(() => {
  seq += 1
})

defineExpose({
  confirmLeaveDirty
})
</script>

<template>
  <div class="stack-volumes">
    <p v-if="!online" class="stack-volumes__hint">服务器离线，无法读取存储卷与卷内文件。</p>

    <div v-else-if="loading && !loaded" class="stack-volumes__loading">
      <n-spin size="small" />
      <span>正在加载编排存储卷…</span>
    </div>

    <div v-else-if="errorText !== ''" class="stack-volumes__error">
      <n-alert type="error" :bordered="false">{{ errorText }}</n-alert>
      <n-button size="small" quaternary @click="loadVolumes">重试</n-button>
    </div>

    <p v-else-if="stackVolumes.length === 0" class="stack-volumes__hint">
      该编排暂无关联的具名存储卷（仅支持在线浏览与操作具名卷；宿主机 bind 目录不在此列）。
    </p>

    <template v-else>
      <div class="stack-volumes__head">
        <div class="stack-volumes__picker" role="tablist" aria-label="编排存储卷切换">
          <n-button
            v-for="item in stackVolumes"
            :key="item.volume.name"
            size="small"
            :type="item.volume.name === selectedVolume ? 'primary' : 'default'"
            :secondary="item.volume.name === selectedVolume"
            @click="selectVolume(item.volume.name)"
          >
            {{ item.volume.name }}
          </n-button>
        </div>

        <div class="stack-volumes__actions">
          <n-button size="small" :loading="loading" @click="handleRefresh">刷新</n-button>
          <n-button
            size="small"
            quaternary
            :disabled="selectedVolume === ''"
            @click="openStandalone"
          >
            独立页打开
          </n-button>
        </div>
      </div>

      <div v-if="activeItem !== null" class="stack-volumes__meta">
        <n-tag
          size="small"
          :bordered="false"
          :type="activeItem.source === 'external' ? 'warning' : 'default'"
        >
          {{ activeItem.source === 'external' ? '外部卷' : '项目卷' }}
        </n-tag>
        <n-tag v-if="activeItem.volume.driver !== ''" size="small" :bordered="false">
          驱动：{{ activeItem.volume.driver }}
        </n-tag>
        <span v-if="activeItem.usedByStackContainers.length > 0" class="stack-volumes__meta-text">
          挂载容器：{{ activeItem.usedByStackContainers.join('、') }}
        </span>
        <span v-else class="stack-volumes__meta-text">当前无运行中或已挂载的编排容器</span>
      </div>

      <volume-file-browser
        v-if="selectedVolume !== ''"
        ref="browserRef"
        :agent-id="agentId"
        :volume="selectedVolume"
        :online="online"
      />
    </template>
  </div>
</template>

<style scoped>
.stack-volumes {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.stack-volumes__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.stack-volumes__picker {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.stack-volumes__actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.stack-volumes__meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.stack-volumes__meta-text,
.stack-volumes__hint {
  margin: 0;
  font-size: 13px;
  color: var(--arkade-text-tertiary);
}

.stack-volumes__loading {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--arkade-text-tertiary);
}

.stack-volumes__error {
  display: flex;
  align-items: center;
  gap: 8px;
}

.stack-volumes__error :deep(.n-alert) {
  flex: 1;
}
</style>
