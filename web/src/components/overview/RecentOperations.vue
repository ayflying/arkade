<script setup lang="ts">
import { shallowRef, watch } from 'vue'
import { listAudit } from '@/api/audit'
import { AUDIT_RESULT_FAILED, AUDIT_RESULT_SUCCESS, type AuditEntry } from '@/types/audit'
import { formatAbsoluteTime } from '@/utils/formatTime'
import AppIcon from '@/components/common/AppIcon.vue'

const props = defineProps<{ refreshKey: number }>()
const entries = shallowRef<AuditEntry[]>()
const failed = shallowRef(false)

// 只在进入页面或主动刷新时查询，不为审计另设轮询。
watch(() => props.refreshKey, async (_, __, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  try {
    const result = await listAudit({ limit: 3 })
    if (!current) return
    entries.value = result.items ?? []
    failed.value = false
  } catch {
    if (!current) return
    entries.value = undefined
    failed.value = true
  }
}, { immediate: true })
</script>

<template>
  <section aria-labelledby="recent-title">
    <header><h2 id="recent-title">最近操作</h2><router-link :to="{ name: 'audit' }">查看全部</router-link></header>
    <p v-if="failed">暂时无法读取操作记录，请刷新重试。</p>
    <p v-else-if="!entries">正在读取操作记录…</p>
    <p v-else-if="!entries.length">暂无操作记录</p>
    <ul v-else>
      <li v-for="row in entries" :key="row.id">
        <span v-if="row.result === AUDIT_RESULT_SUCCESS" class="success"><app-icon name="check" />成功</span>
        <span v-else-if="row.result === AUDIT_RESULT_FAILED" class="failed">失败</span>
        <span v-else>未知</span>
        <span>{{ row.action_label || row.action }}</span>
        <strong>{{ [row.agent_name, row.target].filter(Boolean).join(' / ') || '—' }}</strong>
        <span>{{ row.username?.trim() || (row.user_id ? '未知用户' : '未认证') }}</span>
        <time>{{ formatAbsoluteTime(row.created_at) }}</time>
      </li>
    </ul>
  </section>
</template>

<style scoped>
section { padding-top: 24px; margin-bottom: 28px; }
header, .success { display: flex; align-items: center; gap: 6px; }
header { justify-content: space-between; margin-bottom: 10px; }
h2 { margin: 0; font-size: 18px; }
a { color: var(--arkade-primary); text-decoration: none; }
a:hover { text-decoration: underline; }
.success { color: var(--arkade-success); }
.success svg { width: 16px; height: 16px; flex: none; }
.failed { color: var(--arkade-danger); }
ul { list-style: none; margin: 0; padding: 0; }
li {
  display: grid; grid-template-columns: 1fr 2fr 3fr 1.5fr auto;
  gap: 14px; align-items: center; padding: 13px 0; overflow-wrap: anywhere;
  border-bottom: 1px solid var(--arkade-border-color);
}
time, li span:last-of-type, p { font-size: 13px; color: var(--arkade-text-secondary); font-variant-numeric: tabular-nums; }
@container (max-width: 720px) {
  li { grid-template-columns: 64px minmax(0, 1fr); gap: 4px 10px; }
  strong, time { grid-column: 2; }
}
</style>
