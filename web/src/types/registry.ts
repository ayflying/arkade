/**
 * 镜像仓库统一授权类型定义（02 规格第 5 节）。
 *
 * 后端返回脱敏视图，永不包含明文或密文密码，只通过 has_password 提示是否已保存凭据。
 */

export type ImageRegistryKind = 'dockerhub' | 'ghcr' | 'harbor' | 'acr' | 'tcr' | 'custom'

export interface ImageRegistry {
  id: string
  name: string
  kind: ImageRegistryKind
  server_address: string
  username: string
  has_password: boolean
  rewrite_prefix: string
  rewrite_target: string
  enabled: boolean
  version: number
  created_at: number
  updated_at: number
}

export interface ImageRegistryInput {
  name: string
  kind: ImageRegistryKind
  server_address: string
  username: string
  password: string
  clear_password: boolean
  rewrite_prefix: string
  rewrite_target: string
  enabled: boolean
  version: number
}

export const REGISTRY_KIND_OPTIONS: Array<{
  label: string
  value: ImageRegistryKind
  defaultServer: string
}> = [
  { label: 'Docker Hub', value: 'dockerhub', defaultServer: 'docker.io' },
  { label: 'GitHub Container Registry (GHCR)', value: 'ghcr', defaultServer: 'ghcr.io' },
  { label: 'Harbor 私有仓库', value: 'harbor', defaultServer: '' },
  { label: '阿里云容器镜像服务 (ACR)', value: 'acr', defaultServer: 'registry.cn-hangzhou.aliyuncs.com' },
  { label: '腾讯云容器镜像服务 (TCR)', value: 'tcr', defaultServer: 'ccr.ccs.tencentyun.com' },
  { label: '自定义 Registry / 镜像加速', value: 'custom', defaultServer: '' }
]

export function registryKindLabel(kind: string): string {
  return REGISTRY_KIND_OPTIONS.find((item) => item.value === kind)?.label ?? '自定义仓库'
}
