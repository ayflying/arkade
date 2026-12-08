/**
 * Agent 在线能力协商辅助函数（P3-5）
 *
 * Hub 在 GET /api/agents 中为每个在线节点返回 `capabilities`（来源：Agent 握手时上报的
 * handler.Registry.Methods() 或本机内置执行器的已注册方法）。
 *
 * 兼容原则：
 * - 当节点离线时，直接返回离线原因；
 * - 当在线节点显式上报了非空 capabilities，但缺少指定方法时，判定为「旧版 Agent 不支持」，
 *   提前禁用按钮并给出清晰升级提示，避免用户提交后才收到 501 unsupported；
 * - 当 capabilities 字段缺失或为空数组时（如旧版 Hub 或测试夹具），采取宽容放行，不误伤正常节点。
 */

import type { Agent } from '@/types/agent'
import { isAgentOnline } from '@/utils/agentAction'

export const CAP_NETWORK_CREATE = 'network.create'
export const CAP_NETWORK_CONNECT = 'network.connect'
export const CAP_NETWORK_DISCONNECT = 'network.disconnect'
export const CAP_VOLUME_CREATE = 'volume.create'
export const CAP_IMAGE_TAG = 'image.tag'
export const CAP_COMPOSE_BACKUP_LIST = 'compose.backup.list'
export const CAP_COMPOSE_BACKUP_IMPORT = 'compose.backup.import.commit'
export const CAP_COMPOSE_CONFIG_READ = 'compose.config.read'
export const CAP_CONTAINER_EXEC = 'container.exec'
export const CAP_CONTAINER_TERMINAL = 'container.terminal.open'
export const CAP_CONTAINER_RECREATE = 'container.recreate'

/**
 * 判断在线 Agent 是否具备指定能力；若未上报能力清单则宽容视为支持。
 */
export function supportsAgentCapability(
  agent: Pick<Agent, 'status' | 'capabilities'> | null | undefined,
  capability: string
): boolean {
  if (!isAgentOnline(agent)) return false
  const caps = agent?.capabilities
  if (!Array.isArray(caps) || caps.length === 0) return true
  return caps.includes(capability)
}

/**
 * 返回执行某项能力前的禁用原因；返回 null 表示当前可执行。
 */
export function capabilityBlockReason(
  agent: Pick<Agent, 'status' | 'version' | 'capabilities'> | null | undefined,
  capability: string,
  actionLabel: string
): string | null {
  if (!isAgentOnline(agent)) {
    return '服务器当前离线，无法执行此操作'
  }
  if (!supportsAgentCapability(agent, capability)) {
    const ver = agent?.version ? `（当前版本 ${agent.version}）` : ''
    return `该服务器 Agent 版本较旧${ver}，暂不支持「${actionLabel}」，请先升级 Agent`
  }
  return null
}
