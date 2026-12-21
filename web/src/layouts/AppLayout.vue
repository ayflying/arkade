<script setup lang="ts">
/**
 * 业务页布局：左菜单 + 顶栏 + 内容区
 *
 * 三档响应式策略（断点理由见 composables/useResponsive.ts）：
 * - 桌面 >=1024px：NLayoutSider 展开 220px，可手动折叠；
 * - 平板 768–1023px：NLayoutSider 自动折叠为 64px 图标栏（仍可手动展开）；
 * - 手机 <768px   ：不渲染 NLayoutSider，改用 NDrawer 抽屉 + 顶栏汉堡按钮唤出。
 *
 * 关于「为什么手机端用 v-if 而不是让 NLayoutSider 自己隐藏」：
 * NLayoutSider 的 collapse-mode="width" 只是收窄为窄栏，并不会消失；
 * 在 375px 屏幕上留 64px 窄栏会严重挤压内容，因此手机端直接不渲染侧边栏。
 *
 * 关于「折叠状态由谁说了算」：
 * 用户手动折叠的意图需要保留，但跨越断点时应以断点为准
 * （手机→平板要自动收起，平板→桌面要自动展开）。因此用 watch 在档位切换时
 * 重设 collapsed，平时则允许用户手动切换。
 */
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NIcon, NLayout, NLayoutSider } from 'naive-ui'
import AgentStatusTag from '@/components/agent/AgentStatusTag.vue'
import AppBreadcrumb from '@/components/common/AppBreadcrumb.vue'
import AppIcon from '@/components/common/AppIcon.vue'
import AutoRefreshToggle from '@/components/common/AutoRefreshToggle.vue'
import MobileMenuDrawer from '@/components/common/MobileMenuDrawer.vue'
import RuntimeVersionFooter from '@/components/common/RuntimeVersionFooter.vue'
import SidebarBrand from '@/components/common/SidebarBrand.vue'
import SiteMenu from '@/components/common/SiteMenu.vue'
import ThemeToggle from '@/components/common/ThemeToggle.vue'
import UserMenu from '@/components/common/UserMenu.vue'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { SIDER_WIDTH_COLLAPSED, SIDER_WIDTH_EXPANDED, useResponsive } from '@/composables/useResponsive'
import { resolveActiveMenuKey } from '@/layouts/menuConfig'
import { useAuthStore } from '@/stores/auth'
import { agentDisplayName, isAgentDisabled } from '@/utils/agentDisplay'
import { toastError } from '@/utils/feedback'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()

const { isMobile, isTablet } = useResponsive()

/**
 * 当前选中的服务器 id。
 *
 * 改造后侧边菜单是「两层」的：顶部「服务器」入口常驻，
 * 只有选中某台服务器（URL 命中 /agents/:id/*）后，下方才展开
 * 容器/编排/镜像/网络/卷这 5 个操作菜单。
 * 因此 agentId 必须传给 SiteMenu，由它决定渲染哪些菜单项，
 * 并在点击操作菜单时把 id 带进跳转参数。
 */
const { agentId, agent, ensureAgentsLoaded } = useCurrentAgent()

/**
 * 深链进入时补拉服务器列表。
 *
 * 服务器列表原本只在列表页拉取，但用户可以直接打开
 * `/agents/xxx/stacks` 之类的深链，此时 store 是空的，
 * 各页面会误判「服务器离线」并禁用所有操作按钮（实测踩到的 bug）。
 *
 * 这里在布局层兜住：只要 URL 里带了服务器 id 而列表还没加载过，就补拉一次。
 * 放在布局而不是各页面，是因为布局是所有服务器页面的公共父级，只写一处即可。
 * immediate 保证首次挂载就检查；agentId 变化时也再查一次（切到列表页再切回来）。
 */
watch(
  () => agentId.value,
  (id) => {
    if (id !== null) void ensureAgentsLoaded()
  },
  { immediate: true }
)

/** 当前应高亮的菜单 key */
const activeMenuKey = computed<string | null>(() => resolveActiveMenuKey(route.name))

/**
 * 侧边栏是否折叠。
 * 默认按档位给初值：桌面展开、平板收起；之后允许用户手动切换。
 */
const sidebarCollapsed = ref(false)

/**
 * 手机端抽屉是否打开。
 * 切换路由、点击菜单项、窗口变宽离开手机档时都必须关闭，
 * 否则抽屉会挡住新页面。
 */
const drawerVisible = ref(false)

/** 退出登录请求中，防止连点 */
const loggingOut = ref(false)

/**
 * 档位切换时重置折叠状态。
 *
 * 只在档位真正变化时执行（watch 默认非 deep，比较布尔即可），
 * 避免用户在桌面手动折叠后，任何一次无关重渲染又把状态覆盖掉。
 *
 * 规则：
 * - 进入手机档：抽屉关闭（手机端不使用 collapsed）；
 * - 平板：默认收起为图标栏；
 * - 桌面：默认展开。
 * 这三个分支都依赖 isTablet / isMobile 的互斥性（见 useResponsive 的推导逻辑）。
 */
watch(
  [isMobile, isTablet],
  ([mobileNow, tabletNow]) => {
    drawerVisible.value = false
    if (mobileNow) return
    sidebarCollapsed.value = tabletNow
  },
  { immediate: true }
)

/** 路由变化时关闭抽屉（覆盖浏览器前进/后退、外部跳转等非菜单点击场景） */
watch(
  () => route.fullPath,
  () => {
    drawerVisible.value = false
  }
)

/** 汉堡按钮：打开抽屉 */
function openDrawer(): void {
  drawerVisible.value = true
}

/** 抽屉关闭回调 */
function closeDrawer(): void {
  drawerVisible.value = false
}

/** 手动折叠/展开侧边栏（仅宽屏可用） */
function toggleSidebar(): void {
  sidebarCollapsed.value = !sidebarCollapsed.value
}

/**
 * 退出登录。
 * 行为与上一版完全一致：清本地登录态 → 跳登录页；失败也给用户明确反馈。
 */
async function handleLogout(): Promise<void> {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await auth.logout()
    closeDrawer()
    await router.replace('/login')
  } catch {
    toastError('退出登录失败，已清理本地登录状态，请刷新页面')
  } finally {
    loggingOut.value = false
  }
}
</script>

<template>
  <n-layout class="app-shell" has-sider>
    <!-- ===== 宽屏（>=768px）：左侧固定侧边栏 ===== -->
    <n-layout-sider
      v-if="!isMobile"
      class="app-sider"
      bordered
      collapse-mode="width"
      :collapsed="sidebarCollapsed"
      :collapsed-width="SIDER_WIDTH_COLLAPSED"
      :width="SIDER_WIDTH_EXPANDED"
      content-style="display: flex; flex-direction: column; height: 100%; overflow: hidden;"
      @collapse="sidebarCollapsed = true"
      @expand="sidebarCollapsed = false"
    >
      <sidebar-brand :collapsed="sidebarCollapsed" />

      <div class="app-sider__menu">
        <site-menu
          :active-key="activeMenuKey"
          :agent-id="agentId"
          :agent-name="agentDisplayName(agent)"
          :agent-runtime="agent?.runtime ?? ''"
          :collapsed="sidebarCollapsed"
        />
      </div>

      <div class="app-sider__footer">
        <user-menu in-sidebar :compact="sidebarCollapsed" :logging-out="loggingOut" @logout="handleLogout" />
      </div>
    </n-layout-sider>

    <!-- ===== 右侧：顶栏 + 内容区 ===== -->
    <div class="app-body">
      <header class="app-header">
        <n-button
          quaternary
          circle
          class="app-header__hamburger"
          :aria-expanded="isMobile ? drawerVisible : !sidebarCollapsed"
          :aria-label="isMobile ? '打开菜单' : sidebarCollapsed ? '展开菜单' : '收起菜单'"
          @click="isMobile ? openDrawer() : toggleSidebar()"
        >
          <template #icon>
            <n-icon :size="20"><app-icon name="menu" /></n-icon>
          </template>
        </n-button>

        <app-breadcrumb :compact="isMobile" class="app-header__crumbs" />

        <div class="app-header__spacer" />

        <div v-if="agent && !isMobile" class="app-header__status">
          <agent-status-tag :status="agent.status" :disabled="isAgentDisabled(agent)" />
        </div>
        <auto-refresh-toggle :compact="isMobile || isTablet" />
        <theme-toggle />
        <user-menu v-if="isMobile" compact :logging-out="loggingOut" @logout="handleLogout" />
      </header>

      <main class="app-content">
        <div class="app-content__inner">
          <!-- 同类服务器之间切换也要销毁旧页面，防止携带旧机器的选择、草稿或任务。 -->
          <router-view :key="agentId ?? undefined" />
        </div>
      </main>
      <runtime-version-footer />
    </div>
  </n-layout>

  <!-- ===== 手机端抽屉菜单（具体实现见 MobileMenuDrawer） ===== -->
  <mobile-menu-drawer
    v-model:show="drawerVisible"
    :active-key="activeMenuKey"
    :agent-id="agentId"
    :agent-name="agentDisplayName(agent)"
    :agent-runtime="agent?.runtime ?? ''"
    :user-name="auth.displayName"
    :logging-out="loggingOut"
    @navigate="closeDrawer"
    @logout="handleLogout"
  />
</template>

<style scoped>
/* 外层容器撑满视口高度，内部各自滚动 */
.app-shell {
  height: 100vh;
  height: 100dvh;
  background: var(--arkade-page-bg);
}

.app-sider {
  background: var(--arkade-page-bg);
}

.app-sider__menu {
  flex: 1;
  min-height: 0;
  overflow: hidden auto;
  scrollbar-width: thin;
}

.app-sider__footer {
  flex-shrink: 0;
  margin: 0 10px;
  padding: 12px 0;
  border-top: 1px solid var(--arkade-border-color);
}

/* 主区单独滚动，避免布局层的滚动规则影响内部表格、代码编辑器和弹窗。 */
.app-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  height: 100%;
  background: var(--arkade-surface-bg);
}

.app-header {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
  height: var(--arkade-header-height);
  padding: 0 24px;
  border-bottom: 1px solid var(--arkade-border-color);
  min-width: 0;
}

.app-header__hamburger {
  flex-shrink: 0;
  color: var(--arkade-text-secondary);
}

.app-header__crumbs {
  min-width: 0;
  overflow: hidden;
}

.app-header__status {
  flex-shrink: 0;
  max-width: 110px;
  overflow: hidden;
}

.app-header__spacer {
  flex: 1;
}

.app-content {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.app-content__inner {
  min-width: 0;
  max-width: var(--arkade-content-max-width);
  margin: 0 auto;
  padding: 28px 32px;
}

@media (max-width: 1023.98px) {
  .app-header { gap: 8px; padding-inline: 12px; }
  .app-content__inner { padding: 20px; }
}

@media (max-width: 767.98px) {
  .app-header { gap: 4px; padding-inline: 8px; }
  .app-content__inner { padding: 16px 12px; }
}
</style>
