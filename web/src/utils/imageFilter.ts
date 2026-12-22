/**
 * 本地镜像搜索过滤纯函数
 *
 * 与容器/编排列表保持同一口径：不区分大小写、做子串包含匹配，
 * 不引入模糊评分，让用户能准确预测为什么某条镜像命中或未命中。
 *
 * 匹配范围覆盖用户在本地镜像页看到的所有可检索标识：
 * - 镜像标签（tags，如 `nginx:latest`、`ghcr.io/org/app:v1`）；
 * - 无标签镜像保留的仓库名（repositories）；
 * - 镜像 ID（含 `sha256:` 前缀与短 ID）；
 * - 引用该镜像的容器名（container_names）；
 * - 无标签（悬空）展示标记：`无标签`、`<none>`，方便直接筛出悬空镜像。
 */
import type { ImageInfo } from '@/types/resource'

/**
 * 按关键词过滤本地镜像列表（不修改入参数组）。
 */
export function filterImages(images: readonly ImageInfo[], keyword: string): ImageInfo[] {
  const q = keyword.trim().toLowerCase()
  if (q === '') return [...images]

  return images.filter((img) => {
    if (img.id.toLowerCase().includes(q)) return true
    if (img.tags.some((tag) => tag.toLowerCase().includes(q))) return true
    if (img.repositories?.some((repo) => repo.toLowerCase().includes(q))) return true
    if (img.container_names?.some((name) => name.toLowerCase().includes(q))) return true
    // 无标签镜像在表格里显示「无标签」，Docker CLI 里显示 `<none>`，两者都支持检索
    if (img.tags.length === 0 && ('无标签'.includes(q) || '<none>'.includes(q))) return true
    return false
  })
}
