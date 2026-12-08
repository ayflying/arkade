/**
 * 编排配置漂移 Diff 与历史版本/一键回滚类型定义。
 */

export interface DiffLine {
  kind: 'context' | 'add' | 'remove'
  old_line?: number
  new_line?: number
  text: string
}

export interface TextDiff {
  changed: boolean
  added_lines: number
  removed_lines: number
  truncated?: boolean
  lines: DiffLine[]
}

export interface EnvDiffItem {
  key: string
  status: 'added' | 'removed' | 'changed'
  old_preview?: string
  new_preview?: string
}

export interface EnvDiff {
  changed: boolean
  items: EnvDiffItem[]
}

export interface DriftDiffResponse {
  name: string
  in_sync: boolean
  live_exists: boolean
  hub_version: number
  hub_hash: string
  live_hash: string
  hub_has_env: boolean
  live_has_env: boolean
  live_updated_at?: number
  compose_diff: TextDiff
  env_diff: EnvDiff
}

export type DriftResolveStrategy = 'adopt_live' | 'push_hub'

export interface DriftResolveResponse {
  name: string
  strategy: DriftResolveStrategy
  version: number
  config_hash: string
  sync_ok: boolean
  sync_hint?: string
}

export interface RevisionSummary {
  version: number
  config_hash: string
  source: string
  note?: string
  has_env: boolean
  created_at: number
  is_current: boolean
}

export interface RevisionsResponse {
  name: string
  current_version: number
  /** 当前生效的历史版本号（回滚到 v3 时为 3，不与乐观锁 current_version 混用） */
  active_version?: number
  revisions: RevisionSummary[]
}

export interface RevisionDetailResponse {
  name: string
  version: number
  current_version: number
  active_version?: number
  config_hash: string
  source: string
  note?: string
  has_env: boolean
  created_at: number
  content: string
  compose_diff_current: TextDiff
  env_diff_current: EnvDiff
}

export interface RevisionRollbackResponse {
  name: string
  from_version: number
  target_version: number
  new_version: number
  active_version?: number
  config_hash: string
  deployed: boolean
  sync_ok: boolean
  sync_hint?: string
}
