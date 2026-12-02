/**
 * 服务器资源接口：本地镜像 / 网络 / 存储卷
 *
 * ⚠️ 契约状态：按 task-6 描述的预期接口实现，待后端确认后校准。
 *
 * 三者模式一致：GET 列表 + DELETE 单项，因此集中在一个文件里。
 * 删除类接口返回 204 无响应体，故返回 Promise<void>。
 */

import { httpDelete, httpGet, httpPost } from './request'
import type {
  ImageListResponse,
  NetworkListResponse,
  VolumeListResponse
} from '@/types/resource'

export interface CreateNetworkPayload {
  name: string
  driver?: string
  subnet?: string
  gateway?: string
  internal?: boolean
  attachable?: boolean
  labels?: Record<string, string>
}

export interface CreateNetworkResponse {
  id: string
  name: string
  warning?: string
}

export interface ConnectNetworkPayload {
  container_id: string
  aliases?: string[]
  ipv4_address?: string
}

export interface DisconnectNetworkPayload {
  container_id: string
  force?: boolean
}

export interface NetworkAttachResponse {
  network_id: string
  container_id: string
  connected: boolean
}

export interface CreateVolumePayload {
  name: string
  driver?: string
  labels?: Record<string, string>
}

export interface CreateVolumeResponse {
  name: string
  driver: string
  mountpoint?: string
}

export interface TagImagePayload {
  repo: string
  tag?: string
}

export interface TagImageResponse {
  image_id: string
  repo: string
  tag: string
}

/** 拼出某台服务器的资源基础路径 */
function resourceBase(agentId: string, resource: string): string {
  return `/agents/${encodeURIComponent(agentId)}/${resource}`
}

/** 列出本地镜像 */
export async function listImages(agentId: string, signal?: AbortSignal): Promise<ImageListResponse> {
  return httpGet<ImageListResponse>(resourceBase(agentId, 'images'), { signal })
}

/**
 * 删除镜像。
 *
 * @param force 强制删除（即使有容器引用）。有引用时不加 force 会被后端拒绝，
 *              因此前端在「引用容器数 > 0」时要让用户显式勾选强制。
 */
export async function deleteImage(agentId: string, imageId: string, force = false): Promise<void> {
  const query = force ? '?force=true' : ''
  return httpDelete(`${resourceBase(agentId, 'images')}/${encodeURIComponent(imageId)}${query}`)
}

/** 为本地镜像添加新标签 */
export async function tagImage(
  agentId: string,
  imageId: string,
  payload: TagImagePayload
): Promise<TagImageResponse> {
  return httpPost<TagImageResponse>(
    `${resourceBase(agentId, 'images')}/${encodeURIComponent(imageId)}/tag`,
    payload
  )
}

/** 列出网络 */
export async function listNetworks(agentId: string, signal?: AbortSignal): Promise<NetworkListResponse> {
  return httpGet<NetworkListResponse>(resourceBase(agentId, 'networks'), { signal })
}

/** 创建容器网络 */
export async function createNetwork(
  agentId: string,
  payload: CreateNetworkPayload
): Promise<CreateNetworkResponse> {
  return httpPost<CreateNetworkResponse>(resourceBase(agentId, 'networks'), payload)
}

/** 删除网络 */
export async function deleteNetwork(agentId: string, networkId: string): Promise<void> {
  return httpDelete(`${resourceBase(agentId, 'networks')}/${encodeURIComponent(networkId)}`)
}

/** 将容器接入指定网络 */
export async function connectNetwork(
  agentId: string,
  networkId: string,
  payload: ConnectNetworkPayload
): Promise<NetworkAttachResponse> {
  return httpPost<NetworkAttachResponse>(
    `${resourceBase(agentId, 'networks')}/${encodeURIComponent(networkId)}/connect`,
    payload
  )
}

/** 将容器从指定网络断开 */
export async function disconnectNetwork(
  agentId: string,
  networkId: string,
  payload: DisconnectNetworkPayload
): Promise<NetworkAttachResponse> {
  return httpPost<NetworkAttachResponse>(
    `${resourceBase(agentId, 'networks')}/${encodeURIComponent(networkId)}/disconnect`,
    payload
  )
}

/** 列出存储卷 */
export async function listVolumes(agentId: string, signal?: AbortSignal): Promise<VolumeListResponse> {
  return httpGet<VolumeListResponse>(resourceBase(agentId, 'volumes'), { signal })
}

/** 创建存储卷 */
export async function createVolume(
  agentId: string,
  payload: CreateVolumePayload
): Promise<CreateVolumeResponse> {
  return httpPost<CreateVolumeResponse>(resourceBase(agentId, 'volumes'), payload)
}

/** 删除存储卷（数据永久丢失，调用方必须二次确认） */
export async function deleteVolume(agentId: string, name: string): Promise<void> {
  return httpDelete(`${resourceBase(agentId, 'volumes')}/${encodeURIComponent(name)}`)
}
