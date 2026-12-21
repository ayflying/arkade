<script setup lang="ts">
/**
 * 侧边菜单内容（NMenu 封装）
 *
 * 为什么封装：桌面/平板的 NLayoutSider 与手机的 NDrawer 里装的是**同一份**菜单，
 * 高亮、跳转、折叠态提示等行为必须完全一致。抽成一个组件后，
 * 布局组件只负责「把菜单放进哪个容器」，不再重复菜单逻辑。
 *
 * 高亮规则：activeKey 由父组件传入（已通过 menuConfig 做过映射），
 * 这里只做纯渲染、不自己读路由，保证高亮的数据来源唯一。
 */
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { NMenu } from 'naive-ui'
import AgentSwitcher from '@/layouts/AgentSwitcher.vue'
import { buildMenuOptions, isGlobalMenuKey } from '@/layouts/menuConfig'
import { SIDER_WIDTH_COLLAPSED } from '@/composables/useResponsive'

interface Props {
  /** 当前高亮的菜单 key；null 表示不高亮 */
  activeKey: string | null
  /** 当前选中的服务器 id；为 null 时不展开「当前服务器」操作菜单 */
  agentId: string | null
  /**
   * 当前服务器的显示名，用作操作分组标题。
   *
   * **必须与 agentId 来自同一份数据**：两者分别传入却不同源时，
   * 切换服务器会短暂出现「新服务器 id + 旧服务器名」的组合，
   * 用户可能因此在错误的机器上操作。空串时菜单自动退回显示 id。
   */
  agentName?: string
  /** 当前服务器运行时类型（docker / podman / kubernetes），决定展开哪套操作菜单 */
  agentRuntime?: string
  /** 是否折叠为图标窄栏（平板档）；折叠后 NMenu 只显示图标 */
  collapsed?: boolean
  /** 导航完成后的回调（手机端用它关闭抽屉） */
  onNavigate?: () => void
}

const props = withDefaults(defineProps<Props>(), {
  agentName: '',
  agentRuntime: '',
  collapsed: false,
  onNavigate: undefined
})

const router = useRouter()

/**
 * 菜单项随「是否选中服务器」变化，因此必须用 computed。
 *
 * 不用 ref 缓存一次的原因：agentId 会随用户切换服务器实时变化，
 * 操作菜单里的跳转参数必须跟着变，否则切了服务器仍跳到旧服务器。
 */
const auth = useAuthStore()
const menuOptions = computed(() => buildMenuOptions(props.agentId, props.agentName, auth.isAdmin, props.agentRuntime))

/**
 * 菜单点击：key 即 routeName（约定见 menuConfig.buildMenuOptions）。
 *
 * 两类菜单的跳转参数不同：
 * - **全局入口**（概览/服务器/审计）：不带任何参数；
 * - **服务器操作菜单**（容器/编排/镜像/网络/卷）：必须带当前服务器 `:id`，
 *   否则路由匹配不上。
 *
 * 若 agentId 为空而点了操作菜单（理论上不会发生，因为此时不渲染该分组），
 * 退回服务器列表，避免产生 /agents//containers 这类坏路径。
 *
 * 边界处理：
 * - 点击当前已激活项时不重复 push，避免多余导航与高亮闪烁；
 * - 跳转失败（如路由不存在）也要关抽屉，否则抽屉挡在错误页前面。
 */
function handleUpdateValue(key: string): void {
  const isGlobal = isGlobalMenuKey(key)
  const params = isGlobal ? {} : { id: props.agentId ?? '' }

  // 参数缺失时不要拼出坏路径，直接回服务器列表
  if (!isGlobal && (props.agentId === null || props.agentId === '')) {
    void router.push({ name: 'agents' }).finally(() => props.onNavigate?.())
    return
  }

  if (router.currentRoute.value.name === key) {
    props.onNavigate?.()
    return
  }

  void router
    .push({ name: key, params })
    .catch(() => undefined)
    .finally(() => props.onNavigate?.())
}
</script>

<template>
  <nav aria-label="主导航" class="site-nav">
    <agent-switcher :agent-id="agentId" :agent-name="agentName" :active-key="activeKey"
      :collapsed="collapsed" @navigate="onNavigate?.()" />
    <n-menu
      :options="menuOptions"
      :value="activeKey"
      :collapsed="collapsed"
      :collapsed-width="SIDER_WIDTH_COLLAPSED"
      :collapsed-icon-size="18"
      :indent="24"
      @update:value="handleUpdateValue"
    />
  </nav>
</template>

<style scoped>
.site-nav :deep(.n-menu-item-group-title) {
  padding-block: 12px 6px;
  font-size: 12px;
  font-weight: 600;
  color: var(--arkade-text-secondary);
}
.site-nav :deep(.n-menu-item) { height: 36px; margin-top: 3px; }
.site-nav :deep(.n-menu-item-content) { height: 36px; }
.site-nav :deep(.n-menu-item-content::before) { inset-inline: 12px; border-radius: 7px; }
.site-nav :deep(.n-menu-item-content--selected) { font-weight: 600; }
@media (max-width: 767.98px) {
  .site-nav :deep(.n-menu-item), .site-nav :deep(.n-menu-item-content) { height: 44px; }
}
/*
 * 服务器名可能很长（用户自定义），必须截断 + 悬浮看全名，
 * 否则会把侧边栏撑出横向滚动条。
 * title 属性由 menuConfig 渲染时一并设置（原生 tooltip）。
 */
:deep(.menu-group-label) {
  display: block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
