<script setup lang="ts">
/**
 * 编排配置行级 Diff 与 .env 键级差异共用视图。
 * 同时服务「漂移对比弹窗」与「历史版本回滚预览抽屉」。
 */
import { NAlert, NTag } from 'naive-ui'
import type { EnvDiff, TextDiff } from '@/types/stackRevision'

defineProps<{
  composeDiff: TextDiff
  envDiff: EnvDiff
  oldLabel: string
  newLabel: string
}>()

const ENV_STATUS_LABEL: Record<string, string> = {
  added: '新增',
  removed: '移除',
  changed: '变更'
}
const ENV_STATUS_TYPE: Record<string, 'success' | 'error' | 'warning'> = {
  added: 'success',
  removed: 'error',
  changed: 'warning'
}
</script>

<template>
  <div class="diff-viewer">
    <div class="diff-viewer__section">
      <div class="diff-viewer__head">
        <span>compose.yml 差异（{{ oldLabel }} → {{ newLabel }}）</span>
        <span class="diff-viewer__stats">
          <n-tag v-if="!composeDiff.changed" size="small" type="success" :bordered="false">完全一致</n-tag>
          <template v-else>
            <n-tag size="small" type="success" :bordered="false">+{{ composeDiff.added_lines }}</n-tag>
            <n-tag size="small" type="error" :bordered="false">-{{ composeDiff.removed_lines }}</n-tag>
          </template>
        </span>
      </div>
      <n-alert v-if="composeDiff.truncated" type="info" :bordered="false">
        文件行数较大，已按整段对比展示。
      </n-alert>
      <div class="diff-code" role="region" aria-label="compose.yml 差异视图">
        <div
          v-for="(line, idx) in composeDiff.lines"
          :key="idx"
          class="diff-code__line"
          :class="`diff-code__line--${line.kind}`"
        >
          <span class="diff-code__num">{{ line.old_line ?? '' }}</span>
          <span class="diff-code__num">{{ line.new_line ?? '' }}</span>
          <span class="diff-code__sig">{{ line.kind === 'add' ? '+' : line.kind === 'remove' ? '-' : ' ' }}</span>
          <span class="diff-code__text">{{ line.text }}</span>
        </div>
      </div>
    </div>

    <div class="diff-viewer__section">
      <div class="diff-viewer__head">
        <span>.env 环境变量差异（敏感键自动脱敏）</span>
        <n-tag v-if="!envDiff.changed" size="small" type="success" :bordered="false">无差异</n-tag>
        <n-tag v-else size="small" type="warning" :bordered="false">{{ envDiff.items.length }} 项变更</n-tag>
      </div>
      <table v-if="envDiff.items.length > 0" class="env-diff-table">
        <thead>
          <tr>
            <th>变量名</th>
            <th>状态</th>
            <th>{{ oldLabel }}</th>
            <th>{{ newLabel }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in envDiff.items" :key="item.key">
            <td class="env-diff-table__mono">{{ item.key }}</td>
            <td>
              <n-tag size="tiny" :type="ENV_STATUS_TYPE[item.status] ?? 'default'" :bordered="false">
                {{ ENV_STATUS_LABEL[item.status] ?? item.status }}
              </n-tag>
            </td>
            <td class="env-diff-table__mono">{{ item.old_preview || '—' }}</td>
            <td class="env-diff-table__mono">{{ item.new_preview || '—' }}</td>
          </tr>
        </tbody>
      </table>
      <div v-else-if="envDiff.changed" class="diff-viewer__muted">
        仅存在空白行或注释格式差异，无变量键值变化。
      </div>
    </div>
  </div>
</template>

<style scoped>
.diff-viewer { display: flex; flex-direction: column; gap: 16px; }
.diff-viewer__section { display: flex; flex-direction: column; gap: 8px; }
.diff-viewer__head { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-weight: 500; font-size: 13px; }
.diff-viewer__stats { display: flex; align-items: center; gap: 6px; }
.diff-viewer__muted { font-size: 12px; color: var(--arkade-text-tertiary); }
.diff-code { border: 1px solid var(--arkade-border-color); border-radius: 6px; max-height: 360px; overflow: auto; font-family: var(--arkade-font-mono); font-size: 12px; line-height: 1.55; background: var(--arkade-surface-bg); }
.diff-code__line { display: grid; grid-template-columns: 44px 44px 18px 1fr; padding: 0 8px; white-space: pre-wrap; word-break: break-all; }
.diff-code__line--add { background: rgba(24, 160, 88, 0.14); }
.diff-code__line--remove { background: rgba(208, 48, 80, 0.14); }
.diff-code__num { color: var(--arkade-text-tertiary); text-align: right; padding-right: 8px; user-select: none; }
.diff-code__sig { font-weight: 700; user-select: none; }
.env-diff-table { width: 100%; border-collapse: collapse; font-size: 12px; border: 1px solid var(--arkade-border-color); }
.env-diff-table th, .env-diff-table td { text-align: left; padding: 6px 10px; border-bottom: 1px solid var(--arkade-border-color); }
.env-diff-table__mono { font-family: var(--arkade-font-mono); word-break: break-all; }
</style>
