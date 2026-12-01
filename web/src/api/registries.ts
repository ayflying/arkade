import { httpDelete, httpGet, httpPost, httpPut } from './request'
import type { ImageRegistry, ImageRegistryInput } from '@/types/registry'

/** 列出全部已配置的镜像仓库（脱敏视图，不含密码） */
export async function listRegistries(): Promise<ImageRegistry[]> {
  const res = await httpGet<{ registries: ImageRegistry[] }>('/settings/registries')
  return res.registries ?? []
}

/** 新建镜像仓库授权配置 */
export async function createRegistry(input: Omit<ImageRegistryInput, 'version'>): Promise<ImageRegistry> {
  const res = await httpPost<{ registry: ImageRegistry }>('/settings/registries', {
    ...input,
    version: 0
  })
  return res.registry
}

/** 按 CAS 版本号更新镜像仓库授权配置 */
export async function updateRegistry(id: string, input: ImageRegistryInput): Promise<ImageRegistry> {
  const res = await httpPut<{ registry: ImageRegistry }>(
    `/settings/registries/${encodeURIComponent(id)}`,
    input
  )
  return res.registry
}

/** 删除镜像仓库授权配置 */
export async function deleteRegistry(id: string): Promise<void> {
  await httpDelete<{ deleted: boolean }>(`/settings/registries/${encodeURIComponent(id)}`)
}
