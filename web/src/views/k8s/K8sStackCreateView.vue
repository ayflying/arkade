<script setup lang="ts">
/**
 * 新建 K8s / K3s 应用编排独立页（/agents/:id/k8s/stacks/new）。
 *
 * 与 Docker 侧 StackCreateView.vue 共用同一个 StackCreateForm 自定义组件，
 * 保证两边的新建编排格式、视觉与 .env 交互完全一致。
 */
import { onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NFormItem, NInput } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import StackCreateForm from '@/components/stack/StackCreateForm.vue'
import { createK8sStack } from '@/api/k8s'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  id: string
}
const props = defineProps<Props>()
const router = useRouter()
const { isOnline, displayName } = useCurrentAgent()

const formRef = ref<InstanceType<typeof StackCreateForm> | null>(null)
const submitting = ref(false)
const submitError = ref('')

const DEFAULT_MANIFEST = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-web
spec:
  replicas: 1
  selector:
    matchLabels:
      app: demo-web
  template:
    metadata:
      labels:
        app: demo-web
    spec:
      containers:
        - name: nginx
          image: nginx:1.27-alpine
          ports:
            - containerPort: 80
`

const form = ref({
  name: '',
  namespace: 'default',
  content: DEFAULT_MANIFEST,
  envContent: '',
  note: ''
})

const NAME_PATTERN = /^[a-z0-9][a-z0-9_-]{0,63}$/
const NAME_PATTERN_MESSAGE = '只能包含小写字母、数字、下划线和连字符，且需以小写字母或数字开头'

async function handleSubmit(applyNow: boolean): Promise<void> {
  if (!props.id || submitting.value) return
  try {
    await formRef.value?.validate()
  } catch {
    return
  }

  submitting.value = true
  submitError.value = ''
  try {
    const name = form.value.name.trim()
    const res = await createK8sStack(props.id, {
      name,
      namespace: form.value.namespace.trim() || 'default',
      content: form.value.content,
      env_content: form.value.envContent,
      apply: applyNow,
      note: form.value.note.trim()
    })
    toastSuccess(
      applyNow
        ? `编排「${name}」（v${res.stack.version}）已创建并部署 ${res.applied?.length ?? 0} 个资源`
        : `编排「${name}」（v${res.stack.version}）已保存为草稿`
    )
    void router.replace({ name: 'agent-k8s-stack-detail', params: { id: props.id, name } })
  } catch (err) {
    const msg = err instanceof Error ? err.message : '创建编排失败'
    submitError.value = msg
    toastError(msg)
  } finally {
    submitting.value = false
  }
}

function goBack(): void {
  void router.push({ name: 'agent-k8s-stacks', params: { id: props.id } })
}

// 离开页面即清空 .env 与 YAML 内容，避免敏感凭据驻留内存
onUnmounted(() => {
  form.value.envContent = ''
  form.value.content = ''
})
</script>

<template>
  <div class="stack-create">
    <page-header title="新建编排" :subtitle="`在 ${displayName} 上创建新的 Kubernetes 应用编排`">
      <template #actions>
        <n-button size="small" :disabled="submitting" @click="goBack">返回列表</n-button>
        <n-button size="small" :loading="submitting" @click="handleSubmit(false)">仅保存草稿</n-button>
        <n-button size="small" type="primary" :loading="submitting" @click="handleSubmit(true)">
          创建并部署
        </n-button>
      </template>
    </page-header>

    <div v-if="!isOnline" class="stack-create__alert">
      <n-alert type="warning" :bordered="false" title="集群当前离线">
        你仍可选择「仅保存草稿」把编排写入 Hub；待集群恢复在线后再执行部署。
      </n-alert>
    </div>

    <div v-if="submitError !== ''" class="stack-create__alert">
      <n-alert type="error" closable @close="submitError = ''">{{ submitError }}</n-alert>
    </div>

    <stack-create-form
      ref="formRef"
      v-model:name="form.name"
      v-model:content="form.content"
      v-model:env-content="form.envContent"
      name-placeholder="例如 web-app（仅小写字母、数字、下划线、连字符）"
      :name-pattern="NAME_PATTERN"
      :name-pattern-message="NAME_PATTERN_MESSAGE"
      content-label="manifest.yaml（支持 --- 多文档）"
      content-hint="直接粘贴或编辑多文档 YAML；支持 ${VAR} 或 ${VAR:-默认值} 引用下方 .env 变量"
      content-aria-label="Kubernetes YAML 编排内容"
      content-empty-message="请填写 Kubernetes YAML 内容"
      :disabled="submitting"
    >
      <template #after-name>
        <div class="k8s-create__extra-row">
          <n-form-item label="默认命名空间">
            <n-input v-model:value="form.namespace" placeholder="default" :disabled="submitting" />
          </n-form-item>
          <n-form-item label="版本备注（可选）">
            <n-input v-model:value="form.note" placeholder="例如 首次部署 v1" :disabled="submitting" />
          </n-form-item>
        </div>
      </template>
    </stack-create-form>
  </div>
</template>

<style scoped>
.stack-create__alert {
  margin-bottom: 16px;
}

.k8s-create__extra-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 0 16px;
}
</style>
