/**
 * 编排历史备份管理（列表 / 下载 / 恢复 / 删除）类型定义。
 */

export interface StackBackupRecord {
  id: string
  name: string
  created_at: number
  size_bytes: number
  files: string[]
  volumes: string[]
  has_env: boolean
  config_hash?: string
  volume_failed?: boolean
}

export interface StackBackupListResponse {
  name: string
  backups: StackBackupRecord[]
}

export interface StackBackupRestoreRequest {
  restore_volumes: boolean
  stop_before_restore: boolean
  confirmation: boolean
}

export interface StackBackupRestoreResponse {
  name: string
  backup_id: string
  config_hash: string
  version?: number
  hub_synced: boolean
  restored_files: string[]
  restored_volumes: string[]
  warnings?: string[]
}

export interface StackBackupDeleteResponse {
  name: string
  backup_id: string
  deleted: boolean
}
