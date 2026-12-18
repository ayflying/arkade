import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { administrationRoutes } from './administration'
import { installChunkLoadRecovery } from './chunkLoadRecovery'

/**
 * 路由表
 *
 * 结构（改造后）：
 * - /login                        登录页（不需要认证）
 * - /agents                       服务器列表
 * - /agents/:id/containers        容器的容器列表
 * - /agents/:id/stacks            容器编排列表
 * - /agents/:id/stacks/new        新建编排
 * - /agents/:id/stacks/:name      编排详情
 * - /agents/:id/images            本地镜像
 * - /agents/:id/networks          网络
 * - /agents/:id/volumes           存储卷
 *
 * 为什么把 `:id` 提到父级路由：
 * 选中服务器后的 5 个操作页面共享同一个 `:id` 参数。若在每个子路由里各写一遍
 * `:id`，一是重复，二是切换子页面时 `route.params.id` 的引用会变化、
 * 触发不必要的组件重建。用父级 `:id` + 空路径父组件，
 * 可以让「当前服务器」在切换操作页时保持稳定。
 *
 * 用 history 模式：Hub 托管静态文件时必须把未命中的路径回落到 index.html
 * （这一点需要 Hub 侧配合，属于后端职责；前端无法凭空解决）。
 */

/** 服务器操作子路由：都挂在 /agents/:id 之下 */
const agentChildRoutes: RouteRecordRaw[] = [
  {
    path: 'containers',
    name: 'agent-containers',
    component: () => import('@/views/ContainerListView.vue'),
    props: true,
    meta: { title: '容器' }
  },
  {
    // 必须放在 containers 之后：静态段先匹配，否则 'containers' 不会冲突，
    // 但 registers 顺序仍是 namespace 不同即可；这里保持「静态在动态前」的惯例
    path: 'containers/:containerId',
    name: 'agent-container-detail',
    component: () => import('@/views/ContainerDetailView.vue'),
    props: true,
    meta: { title: '容器详情', breadcrumbParent: 'agent-containers' }
  },
  {
    path: 'stacks',
    name: 'agent-stacks',
    component: () => import('@/views/StackListView.vue'),
    props: true,
    meta: { title: '容器编排' }
  },
  {
    path: 'stacks/new',
    name: 'agent-stack-create',
    component: () => import('@/views/StackCreateView.vue'),
    props: true,
    meta: { title: '新建编排', breadcrumbParent: 'agent-stacks' }
  },
  {
    // 必须放在 stacks/:name 之前：否则 'external' 会被当成编排名匹配
    path: 'stacks/external/:name',
    name: 'agent-stack-external-detail',
    redirect: (to) => ({ name: 'agent-stack-detail', params: { id: to.params.id, name: to.params.name }, query: to.query, hash: to.hash })
  },
  {
    // 注意：放在 stacks/new 之后，避免 'new' 被当成编排名匹配
    path: 'stacks/:name',
    name: 'agent-stack-detail',
    component: () => import('@/views/StackDetailView.vue'),
    props: true,
    meta: { title: '编排详情', breadcrumbParent: 'agent-stacks', breadcrumbParam: 'name' }
  },
  {
    path: 'images',
    name: 'agent-images',
    component: () => import('@/views/ImageListView.vue'),
    props: true,
    meta: { title: '本地镜像' }
  },
  {
    path: 'networks',
    name: 'agent-networks',
    component: () => import('@/views/NetworkListView.vue'),
    props: true,
    meta: { title: '网络' }
  },
  {
    path: 'volumes',
    name: 'agent-volumes',
    component: () => import('@/views/VolumeListView.vue'),
    props: true,
    meta: { title: '存储卷' }
  },
  {
    /*
     * 卷内文件管理器。
     *
     * 用独立路由而不是抽屉：需要**可分享的深链接**（把「某个卷的某个目录」
     * 发给同事是运维排障的刚需），且文件编辑是长时间停留的操作。
     *
     * `:name` 是卷名，放在 :id 之后、与 volumes 同级前缀，
     * 避免与 `volumes`（列表页）混淆——路径段多一层 `files`。
     */
    path: 'volumes/:name/files',
    name: 'agent-volume-files',
    component: () => import('@/views/VolumeFilesView.vue'),
    props: true,
    meta: { title: '存储卷文件', breadcrumbParent: 'agent-volumes', breadcrumbParam: 'name' }
  },
  // ───────────────────────── Kubernetes / K3s 集群页面 ─────────────────────────
  {
    path: 'k8s/stacks',
    name: 'agent-k8s-stacks',
    component: () => import('@/views/k8s/K8sStacksView.vue'),
    props: true,
    meta: { title: '应用编排' }
  },
  {
    path: 'k8s/stacks/new',
    name: 'agent-k8s-stack-create',
    component: () => import('@/views/k8s/K8sStackCreateView.vue'),
    props: true,
    meta: { title: '新建应用编排', breadcrumbParent: 'agent-k8s-stacks' }
  },
  {
    path: 'k8s/stacks/:name',
    name: 'agent-k8s-stack-detail',
    component: () => import('@/views/k8s/K8sStackDetailView.vue'),
    props: true,
    meta: { title: '编排详情', breadcrumbParent: 'agent-k8s-stacks', breadcrumbParam: 'name' }
  },
  {
    path: 'k8s/workloads',
    name: 'agent-k8s-workloads',
    component: () => import('@/views/k8s/K8sWorkloadsView.vue'),
    props: true,
    meta: { title: '工作负载' }
  },
  {
    path: 'k8s/pods',
    name: 'agent-k8s-pods',
    component: () => import('@/views/k8s/K8sPodsView.vue'),
    props: true,
    meta: { title: '容器组' }
  },
  {
    path: 'k8s/nodes',
    name: 'agent-k8s-nodes',
    component: () => import('@/views/k8s/K8sNodesView.vue'),
    props: true,
    meta: { title: '集群节点' }
  },
  {
    path: 'k8s/network',
    name: 'agent-k8s-network',
    component: () => import('@/views/k8s/K8sNetworkView.vue'),
    props: true,
    meta: { title: '服务与路由' }
  },
  {
    path: 'k8s/storage',
    name: 'agent-k8s-storage',
    component: () => import('@/views/k8s/K8sStorageView.vue'),
    props: true,
    meta: { title: '配置与存储' }
  }
]

const routes: RouteRecordRaw[] = [
  ...administrationRoutes,
  {
    path: '/',
    // 根路径不单独做页面，直接去概览（登录后的首页）
    redirect: '/overview'
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true, title: '登录' }
  },
  {
    // 需登录的页面统一挂在布局组件下
    path: '/overview',
    component: () => import('@/layouts/AppLayout.vue'),
    children: [
      {
        path: '',
        name: 'overview',
        component: () => import('@/views/OverviewView.vue'),
        meta: { title: '仪表盘' }
      }
    ]
  },
  {
    path: '/audit',
    component: () => import('@/layouts/AppLayout.vue'),
    children: [
      {
        path: '',
        name: 'audit',
        component: () => import('@/views/AuditView.vue'),
        meta: { title: '操作审计' }
      }
    ]
  },
  {
    path: '/agents',
    component: () => import('@/layouts/AppLayout.vue'),
    children: [
      {
        path: '',
        name: 'agents',
        component: () => import('@/views/AgentListView.vue'),
        meta: { title: '服务器' }
      },
      {
        // 空路径父级：只为承载 :id 参数与子路由，自身不渲染内容。
        // 只写了 /agents/<id> 而没带子页面时（比如手动改地址、旧书签），
        // 默认落到「容器编排」——与从列表点进服务器的落地页保持一致。
        path: ':id',
        redirect: (to) => ({ name: 'agent-stacks', params: { id: to.params.id } }),
        children: [
          ...agentChildRoutes
        ]
      }
    ]
  },
  {
    // 兜底：未知路径回到概览，避免白屏
    path: '/:pathMatch(.*)*',
    redirect: '/overview'
  }
]

export const router = createRouter({
  history: createWebHistory(),
  routes
})

/*
 * 懒加载失败兜底：升级后旧页面点菜单会「静默没反应」，
 * 这里改成带目标地址自动刷新一次，并给出提示。详见 chunkLoadRecovery.ts。
 */
installChunkLoadRecovery(router)

/** 登录页路径常量：守卫与退出登录后跳转共用，避免字符串写错 */
export const LOGIN_PATH = '/login'

/**
 * 业务首页路径：登录成功后的落地页。
 *
 * 从服务器列表改成概览页——用户登录后最先要知道的是「整体有没有问题」，
 * 而不是某台机器的容器列表。
 */
export const HOME_PATH = '/overview'
