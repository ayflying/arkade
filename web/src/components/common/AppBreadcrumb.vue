<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppIcon from './AppIcon.vue'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { buildBreadcrumbs } from '@/router/breadcrumbs'

interface Props {
  /** 手机档：只保留最后一级 */
  compact?: boolean
}

const props = withDefaults(defineProps<Props>(), { compact: false })

const route = useRoute()
const router = useRouter()
const { agentId, displayName } = useCurrentAgent()

const allItems = computed(() => buildBreadcrumbs(
  route,
  agentId.value === null ? null : { id: agentId.value, label: displayName.value },
  (to) => router.resolve(to).meta
))

// 服务器列表已有侧栏入口。手机优先保留当前机器名，避免在详情页分不清操作目标。
const visibleItems = computed(() => {
  if (!agentId.value) return allItems.value
  const items = allItems.value.slice(1)
  return props.compact ? [items[0]!, items[items.length - 1]!] : items
})
</script>

<template>
  <nav class="crumbs" aria-label="当前位置">
    <template v-for="(item, index) in visibleItems" :key="index">
      <app-icon v-if="index" name="chevron-right" />
      <router-link v-if="item.to" :to="item.to" :title="item.label">{{ item.label }}</router-link>
      <span v-else :title="item.label" :aria-current="index === visibleItems.length - 1 ? 'page' : undefined">{{ item.label }}</span>
    </template>
  </nav>
</template>

<style scoped>
.crumbs {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 14px;
  color: var(--arkade-text-secondary);
  /* 面包屑可能在窄屏被挤压：允许收缩并隐藏溢出，不撑破顶栏 */
  min-width: 0;
  overflow: hidden;
}

.crumbs a {
  color: inherit;
  text-decoration: none;
}

.crumbs a:hover {
  color: var(--arkade-primary);
  text-decoration: underline;
}

.crumbs [aria-current] {
  color: var(--arkade-text-primary);
  font-weight: 500;
}

.crumbs svg {
  width: 15px;
  height: 15px;
  flex-shrink: 0;
}

/* 面包屑单级文字过长时省略，避免长机器名把顶栏撑破 */
.crumbs a, .crumbs span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-width: 767.98px) {
  .crumbs { gap: 3px; font-size: 13px; }
}
</style>
