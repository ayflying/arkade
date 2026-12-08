/**
 * 编排历史备份管理 API 客户端。
 *
 * 契约对齐 hub/api/stacks/v1/backups.go 与 hub/internal/controller/stacks/backups.go。
 */

import { httpDelete, httpGet, httpPost, httpPut } from './request'
import { ApiError } from '@/types/api'
import type {
  StackBackupDeleteResponse,
  StackBackupImportOptions,
  StackBackupImportResponse,
  StackBackupListResponse,
  StackBackupRestoreRequest,
  StackBackupRestoreResponse,
  StackBackupSchedule,
  StackBackupScheduleInput,
  StackBackupSchedulePreview
} from '@/types/stackBackup'

/** 外部备份包上传上限：256 MiB（与 Agent 打包下载上限一致） */
export const BACKUP_IMPORT_MAX_BYTES = 256 * 1024 * 1024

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

export async function previewStackBackupSchedule(
  agentId: string,
  name: string,
  cronExpr: string,
  count = 5
): Promise<StackBackupSchedulePreview> {
  const q = new URLSearchParams({ cron_expr: cronExpr, count: String(count) })
  const data = await httpGet<StackBackupSchedulePreview>(`${schedulePath(agentId, name)}/preview?${q.toString()}`)
  return {
    valid: data?.valid === true,
    error: data?.error,
    cron_expr: data?.cron_expr ?? cronExpr,
    server_timezone: data?.server_timezone ?? '',
    server_offset_seconds: typeof data?.server_offset_seconds === 'number' ? data.server_offset_seconds : 0,
    upcoming_runs: Array.isArray(data?.upcoming_runs) ? data.upcoming_runs : []
  }
}

/**
 * 根据下载的备份文件名推断默认编排名称，例如：
 * - `my-blog-20261208-193000.tar.gz` -> `my-blog`
 * - `my-blog-20261208-193000-1.tar.gz` -> `my-blog`
 */
export function inferStackNameFromBackupFilename(filename: string): string {
  const base = filename.trim().replace(/^.*[\\/]/, '')
  const stripped = base.replace(/\.(tar\.gz|tgz)$/i, '')
  const withoutStamp = stripped.replace(/-\d{8}-\d{6}(?:-\d+)?$/, '')
  return withoutStamp.trim()
}

/**
 * 通过 XHR 流式上传外部下载的 .tar.gz 备份包并可选立即恢复编排与数据卷。
 * 使用原始二进制流 + X-Archive-Size + X-Arkade-Request（与镜像导入保持一致），支持真实上传进度与取消。
 */
export function importStackBackup(
  agentId: string,
  name: string,
  file: File,
  options: StackBackupImportOptions,
  transfer: {
    signal?: AbortSignal
    onProgress?: (loaded: number, total: number) => void
  } = {}
): Promise<StackBackupImportResponse> {
  return new Promise<StackBackupImportResponse>((resolve, reject) => {
    const q = new URLSearchParams({
      restore_now: options.restore_now ? 'true' : 'false',
      restore_volumes: options.restore_volumes ? 'true' : 'false',
      stop_before_restore: options.stop_before_restore ? 'true' : 'false',
      overwrite_existing: options.overwrite_existing ? 'true' : 'false',
      confirmation: options.confirmation ? 'true' : 'false'
    })
    const xhr = new XMLHttpRequest()
    xhr.open('POST', `/api${backupsBase(agentId, name)}/import?${q.toString()}`, true)
    xhr.setRequestHeader('Content-Type', 'application/gzip')
    xhr.setRequestHeader('Accept', 'application/json')
    xhr.setRequestHeader('X-Arkade-Request', '1')
    xhr.setRequestHeader('X-Archive-Size', String(file.size))
    xhr.withCredentials = true

    const cleanup = (): void => {
      transfer.signal?.removeEventListener('abort', handleAbort)
    }

    function handleAbort(): void {
      xhr.abort()
    }

    if (transfer.signal !== undefined) {
      if (transfer.signal.aborted) {
        reject(new DOMException('上传已取消', 'AbortError'))
        return
      }
      transfer.signal.addEventListener('abort', handleAbort)
    }

    if (transfer.onProgress !== undefined) {
      const onProgress = transfer.onProgress
      xhr.upload.onprogress = (event: ProgressEvent): void => {
        if (!event.lengthComputable) return
        onProgress(event.loaded, event.total)
      }
    }

    xhr.onload = (): void => {
      cleanup()
      let parsed: unknown = null
      try {
        parsed = xhr.responseText ? JSON.parse(xhr.responseText) : null
      } catch {
        parsed = null
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        const res = (parsed ?? {}) as StackBackupImportResponse
        resolve({
          ...res,
          restored_files: Array.isArray(res.restored_files) ? res.restored_files : [],
          restored_volumes: Array.isArray(res.restored_volumes) ? res.restored_volumes : []
        })
        return
      }
      const errBody = parsed as { error?: string; message?: string } | null
      const msg = errBody?.message || `上传恢复备份失败（HTTP ${xhr.status}）`
      reject(new ApiError(xhr.status, errBody?.error || 'request_failed', msg))
    }

    xhr.onerror = (): void => {
      cleanup()
      reject(new ApiError(0, 'network_error', '网络异常，上传备份包中断'))
    }

    xhr.onabort = (): void => {
      cleanup()
      reject(new DOMException('上传已取消', 'AbortError'))
    }

    xhr.send(file)
  })
}
