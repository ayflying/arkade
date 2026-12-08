/**
 * 编排配置漂移 Diff 与历史版本/一键回滚 API 客户端。
 *
 * 契约对齐 hub/api/stacks/v1/revisions.go 与 hub/internal/controller/stacks/revisions.go。
 */

import { httpGet, httpPost } from './request'
import type {
  DriftDiffResponse,
  DriftResolveResponse,
  DriftResolveStrategy,
  RevisionDetailResponse,
  RevisionRollbackResponse,
  RevisionsResponse
} from '@/types/stackRevision'

function stackBase(agentId: string, name: string): string {
  return `/agents/${encodeURIComponent(agentId)}/stacks/${encodeURIComponent(name)}`
}

export async function getStackDriftDiff(agentId: string, name: string): Promise<DriftDiffResponse> {
  return httpGet<DriftDiffResponse>(`${stackBase(agentId, name)}/drift-diff`)
}

export async function resolveStackDrift(
  agentId: string,
  name: string,
  strategy: DriftResolveStrategy,
  version: number
): Promise<DriftResolveResponse> {
  return httpPost<DriftResolveResponse>(`${stackBase(agentId, name)}/drift-resolve`, {
    strategy,
    version
  })
}

export async function listStackRevisions(agentId: string, name: string): Promise<RevisionsResponse> {
  const res = await httpGet<RevisionsResponse>(`${stackBase(agentId, name)}/revisions`)
  const currentVersion = res?.current_version ?? 0
  return {
    name: res?.name ?? name,
    current_version: currentVersion,
    active_version: res?.active_version ?? currentVersion,
    revisions: Array.isArray(res?.revisions) ? res.revisions : []
  }
}

export async function getStackRevision(
  agentId: string,
  name: string,
  version: number
): Promise<RevisionDetailResponse> {
  return httpGet<RevisionDetailResponse>(`${stackBase(agentId, name)}/revisions/${version}`)
}

export async function rollbackStackRevision(
  agentId: string,
  name: string,
  targetVersion: number,
  currentVersion: number,
  deploy: boolean
): Promise<RevisionRollbackResponse> {
  return httpPost<RevisionRollbackResponse>(
    `${stackBase(agentId, name)}/revisions/${targetVersion}/rollback`,
    {
      current_version: currentVersion,
      deploy
    }
  )
}
