/**
 * 编排历史备份管理 API 客户端。
 *
 * 契约对齐 hub/api/stacks/v1/backups.go 与 hub/internal/controller/stacks/backups.go。
 */

import { httpDelete, httpGet, httpPost, httpPut } from './request'
import type {
  StackBackupDeleteResponse,
  StackBackupListResponse,
  StackBackupRestoreRequest,
  StackBackupRestoreResponse,
  StackBackupSchedule,
  StackBackupScheduleInput
} from '@/types/stackBackup'

function backupsBase(agentId: string, name: string): string {
  return `/agents/${encodeURIComponent(agentId)}/stacks/${encodeURIComponent(name)}/backups`
}

function schedulePath(agentId: string, name: string): string {
  return `/agents/${encodeURIComponent(agentId)}/stacks/${encodeURIComponent(name)}/backup-schedule`
}

export async function listStackBackups(agentId: string, name: string): Promise<StackBackupListResponse> {
  const data = await httpGet<StackBackupListResponse>(backupsBase(agentId, name))
  return {
    name: data?.name ?? name,
    backups: Array.isArray(data?.backups) ? data.backups : []
  }
}

/**
 * 构造浏览器直接下载备份归档（.tar.gz）的地址。
 * 后端响应附带 Content-Disposition: attachment 与 Cache-Control: no-store。
 */
export function stackBackupDownloadUrl(agentId: string, name: string, backupId: string): string {
  return `/api${backupsBase(agentId, name)}/${encodeURIComponent(backupId)}/download`
}

export async function restoreStackBackup(
  agentId: string,
  name: string,
  backupId: string,
  payload: StackBackupRestoreRequest
): Promise<StackBackupRestoreResponse> {
  return httpPost<StackBackupRestoreResponse>(
    `${backupsBase(agentId, name)}/${encodeURIComponent(backupId)}/restore`,
    payload
  )
}

export async function deleteStackBackup(
  agentId: string,
  name: string,
  backupId: string
): Promise<StackBackupDeleteResponse> {
  return httpDelete<StackBackupDeleteResponse>(
    `${backupsBase(agentId, name)}/${encodeURIComponent(backupId)}`
  )
}

export async function getStackBackupSchedule(agentId: string, name: string): Promise<StackBackupSchedule> {
  return httpGet<StackBackupSchedule>(schedulePath(agentId, name))
}

export async function saveStackBackupSchedule(
  agentId: string,
  name: string,
  payload: StackBackupScheduleInput
): Promise<StackBackupSchedule> {
  return httpPut<StackBackupSchedule>(schedulePath(agentId, name), payload)
}

export async function deleteStackBackupSchedule(agentId: string, name: string): Promise<{ deleted: boolean }> {
  return httpDelete<{ deleted: boolean }>(schedulePath(agentId, name))
}
