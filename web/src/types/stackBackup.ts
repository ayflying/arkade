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

export interface StackBackupSchedule {
  configured: boolean
  enabled: boolean
  cron_expr: string
  include_volumes: boolean
  last_run_at: number
  last_status: string
  last_error?: string
  next_run_at: number
  updated_at: number
  server_timezone?: string
  server_offset_seconds?: number
}

export interface StackBackupSchedulePreview {
  valid: boolean
  error?: string
  cron_expr: string
  server_timezone: string
  server_offset_seconds: number
  upcoming_runs: number[]
}

export interface StackBackupScheduleInput {
  enabled: boolean
  cron_expr: string
  include_volumes: boolean
}

export interface StackBackupImportOptions {
  restore_now: boolean
  restore_volumes: boolean
  stop_before_restore: boolean
  overwrite_existing: boolean
  confirmation: boolean
}

export interface StackBackupImportResponse {
  name: string
  backup: StackBackupRecord
  restored: boolean
  created_stack: boolean
  hub_synced: boolean
  config_hash?: string
  version?: number
  restored_files: string[]
  restored_volumes: string[]
  warnings?: string[]
}
