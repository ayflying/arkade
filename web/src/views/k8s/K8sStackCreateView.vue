<script setup lang="ts">
/**
 * 新建 K8s / K3s 应用编排独立页（/agents/:id/k8s/stacks/new）。
 *
 * 与 Docker 侧 StackCreateView.vue 保持一致的布局与操作体验：
 * 独立全宽编辑页（不使用弹窗），包含编排名、默认命名空间、大面积 YAML 编辑器，
 * 以及紧贴下方的折叠打码 .env 环境变量编辑区（部署前按 ${VAR} / ${VAR:-default} 执行模板替换）。
 */
import { computed, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NForm, NFormItem, NInput } from 'naive-ui'
import type { FormInst, FormRules } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import CodeEditor from '@/components/common/CodeEditor.vue'
import StackEnvEditor from '@/components/stack/StackEnvEditor.vue'
import { createK8sStack } from '@/api/k8s'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  id: string
}
const props = defineProps<Props>()
const router = useRouter()
const { isOnline, displayName } = useCurrentAgent()

const formRef = ref<FormInst | null>(null)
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

const rules: FormRules = {
  name: [
    { required: true, message: '请输入编排名', trigger: ['input', 'blur'] },
    {
      validator: (_rule, value: string) => {
        if (value === '') return true
        if (!NAME_PATTERN.test(value)) {
          return new Error('只能包含小写字母、数字、下划线和连字符，且需以小写字母或数字开头')
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ],
  content: [
    { required: true, message: '请填写 Kubernetes YAML 内容', trigger: ['input', 'blur'] },
    {
      validator: (_rule, value: string) => {
        if (value.trim() === '') return new Error('YAML 内容不能为空')
        return true
      },
      trigger: ['input', 'blur']
    }
  ]
}

const lineCount = computed(() => form.value.content.split('\n').length)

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

    <div class="stack-create__card">
      <n-form ref="formRef" :model="form" :rules="rules" label-placement="top">
        <div class="stack-create__meta-row">
          <n-form-item label="编排名" path="name">
            <n-input
              v-model:value="form.name"
              placeholder="例如 web-app（仅小写字母、数字、下划线、连字符）"
              :disabled="submitting"
            />
          </n-form-item>
          <n-form-item label="默认命名空间">
            <n-input
              v-model:value="form.namespace"
              placeholder="default"
              :disabled="submitting"
            />
          </n-form-item>
          <n-form-item label="版本备注（可选）">
            <n-input
              v-model:value="form.note"
              placeholder="例如 首次部署 v1"
              :disabled="submitting"
            />
          </n-form-item>
        </div>

        <n-form-item label="manifest.yaml（支持 --- 多文档）" path="content">
          <div class="editor">
            <div class="editor__bar">
              <span class="editor__hint">支持多文档 Kubernetes YAML；可使用 ${VAR} 或 ${VAR:-默认值} 引用下方 .env 变量</span>
              <span class="editor__meta">{{ lineCount }} 行</span>
            </div>
            <code-editor
              v-model="form.content"
              aria-label="Kubernetes YAML 编排内容"
              :disabled="submitting"
              :min-height="380"
              :max-height="560"
            />
          </div>
        </n-form-item>

        <n-form-item label="环境变量 .env">
          <stack-env-editor
            v-model="form.envContent"
            :disabled="submitting"
            class="stack-create__env"
          />
        </n-form-item>
      </n-form>
    </div>
  </div>
</template>

<style scoped>
.stack-create__alert {
  margin-bottom: var(--space-4, 16px);
}
.stack-create__card {
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg, 10px);
  padding: var(--space-5, 20px);
}
.stack-create__meta-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 0 16px;
}
.stack-create__env {
  width: 100%;
}
.editor {
  width: 100%;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md, 8px);
  overflow: hidden;
}
.editor__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 12px;
  font-size: 12px;
  color: var(--text-muted);
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-subtle);
}
.editor__meta {
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
</style>
