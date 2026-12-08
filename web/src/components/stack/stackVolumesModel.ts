import type { Container } from '@/types/container'
import type { VolumeInfo } from '@/types/resource'

/** Docker Compose 写入到项目声明卷上的标准项目标签 */
export const COMPOSE_PROJECT_LABEL = 'com.docker.compose.project'

/** 卷归属来源：项目声明卷，或本编排容器挂载的外部具名卷 */
export type StackVolumeSource = 'project' | 'external'

/** 编排详情页「存储卷」页签中的单条卷记录 */
export interface StackVolumeItem {
  volume: VolumeInfo
  source: StackVolumeSource
  /** 本编排里实际引用该卷的容器名（已去掉前导 / 并排序） */
  usedByStackContainers: string[]
}

/** 规范化容器名：Docker API 偶尔保留前导斜杠，统一去掉再比对 */
function normalizeContainerName(name: string): string {
  return name.trim().replace(/^\/+/, '')
}

/**
 * 从服务器全部存储卷中筛选出属于指定编排的具名卷。
 *
 * ## 为什么用「标签 + 容器引用」而不是卷名前缀
 *
 * 1. `com.docker.compose.project === stackName` 能精准命中 Docker Compose
 *    为当前编排创建的全部具名卷——即便编排已停止或容器已被 `compose down`
 *    移除，只要卷还在就能继续浏览与维护卷内文件；
 * 2. 若编排通过 `external: true` 挂载了已有具名卷，该卷不会带本项目的
 *    project 标签，因此补充「是否被当前编排的容器挂载」判据，并将其标为
 *    `external` 提醒用户它可能是共享卷；
 * 3. **绝不按 `stackName_` 前缀猜测**：编排 `app` 会误把 `app_v2_data`
 *    当成自己的卷，导致用户改错别的项目的在线数据。
 */
export function filterStackVolumes(
  volumes: readonly VolumeInfo[],
  stackName: string,
  containers: readonly Pick<Container, 'name'>[]
): StackVolumeItem[] {
  const targetStack = stackName.trim()
  if (targetStack === '') return []

  const stackContainerSet = new Set<string>()
  for (const container of containers) {
    const normalized = normalizeContainerName(container.name ?? '')
    if (normalized !== '') stackContainerSet.add(normalized)
  }

  const matched: StackVolumeItem[] = []
  for (const volume of volumes) {
    const isProjectVolume = volume.labels?.[COMPOSE_PROJECT_LABEL] === targetStack
    const usedByStackContainers: string[] = []
    if (Array.isArray(volume.containers)) {
      for (const rawName of volume.containers) {
        const normalized = normalizeContainerName(rawName)
        if (normalized !== '' && stackContainerSet.has(normalized)) {
          usedByStackContainers.push(normalized)
        }
      }
      usedByStackContainers.sort((a, b) => a.localeCompare(b, 'zh-Hans-CN'))
    }

    if (!isProjectVolume && usedByStackContainers.length === 0) continue
    matched.push({
      volume,
      source: isProjectVolume ? 'project' : 'external',
      usedByStackContainers
    })
  }

  // 项目卷优先，其次按卷名稳定排序，避免每次刷新顺序跳动
  return matched.sort((a, b) => {
    if (a.source !== b.source) return a.source === 'project' ? -1 : 1
    return a.volume.name.localeCompare(b.volume.name, 'zh-Hans-CN')
  })
}

/**
 * 选出当前应激活的卷名。
 *
 * 列表刷新时若原选中卷仍在，保持不动（避免把用户正在编辑的文件切走）；
 * 否则默认选中第一项，空列表返回空串。
 */
export function pickSelectedVolume(
  items: readonly StackVolumeItem[],
  currentSelected: string
): string {
  if (items.length === 0) return ''
  if (currentSelected !== '' && items.some((item) => item.volume.name === currentSelected)) {
    return currentSelected
  }
  return items[0].volume.name
}
