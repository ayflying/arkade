<script setup lang="ts">
/**
 * K3s 添加 Worker 节点命令生成弹窗：
 * 自动预填控制面地址，支持国内镜像源加速与公网外网 IP 选项，一键复制单行命令。
 */
import { computed, ref, watch } from 'vue'
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NModal, NSpace } from 'naive-ui'
import type { K8sNodeInfo } from '@/types/k8s'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  show: boolean
  nodes: K8sNodeInfo[]
}
const props = defineProps<Props>()
const emit = defineEmits<{
  'update:show': [value: boolean]
}>()

const serverUrl = ref('')
const nodeToken = ref('')
const nodeExternalIp = ref('')
const nodeName = ref('')
const useChinaMirror = ref(true)

const TOKEN_CMD = 'sudo cat /var/lib/rancher/k3s/server/node-token'

watch(
  () => props.show,
  (show) => {
    if (!show) return
    if (serverUrl.value.trim() === '') {
      const cp = props.nodes.find((n) => n.roles.includes('control-plane')) ?? props.nodes[0]
      if (cp?.internal_ip) {
        serverUrl.value = `https://${cp.internal_ip}:6443`
      }
    }
  }
)

function shellQuote(val: string): string {
  return `'${val.replace(/'/g, `'\\''`)}'`
}

const joinCommand = computed(() => {
  const url = serverUrl.value.trim() || 'https://<主节点IP>:6443'
  const token = nodeToken.value.trim() || '<粘贴主节点的node-token>'
  const envParts: string[] = []
  if (useChinaMirror.value) {
    envParts.push('INSTALL_K3S_MIRROR=cn')
  }
  envParts.push(`K3S_URL=${shellQuote(url)}`)
  envParts.push(`K3S_TOKEN=${shellQuote(token)}`)

  const extraArgs: string[] = []
  if (nodeName.value.trim() !== '') {
    extraArgs.push(`--node-name ${shellQuote(nodeName.value.trim())}`)
  }
  if (nodeExternalIp.value.trim() !== '') {
    extraArgs.push(`--node-external-ip ${shellQuote(nodeExternalIp.value.trim())}`)
  }

  const scriptUrl = useChinaMirror.value
    ? 'https://rancher-mirror.rancher.cn/k3s/k3s-install.sh'
    : 'https://get.k3s.io'

  const tail = extraArgs.length > 0 ? ` sh -s - agent ${extraArgs.join(' ')}` : ' sh -'
  return `curl -sfL ${scriptUrl} | ${envParts.join(' ')}${tail}`
})

async function copyText(text: string, label: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toastSuccess(`已复制${label}`)
  } catch {
    toastError('浏览器禁止自动复制，请手动选中复制')
  }
}
</script>

<template>
  <n-modal
    :show="props.show"
    preset="card"
    title="添加 K3s 工作节点"
    style="width: 660px; max-width: 94vw"
    @update:show="emit('update:show', $event)"
  >
    <n-alert type="info" :bordered="false" style="margin-bottom: 14px">
      第 1 步：在 K3s 主节点上执行下方命令获取集群加入令牌（Token），然后填入下方输入框即可自动拼出完整的单行加入命令。
    </n-alert>

    <div class="cmd-box">
      <code>{{ TOKEN_CMD }}</code>
      <n-button size="tiny" secondary @click="copyText(TOKEN_CMD, '获取 Token 命令')">复制</n-button>
    </div>

    <n-form label-placement="top" size="small" style="margin-top: 14px">
      <div class="join-grid">
        <n-form-item label="主节点地址（K3S_URL，跨网请改为公网 IP/域名）">
          <n-input v-model:value="serverUrl" placeholder="https://1.2.3.4:6443" />
        </n-form-item>
        <n-form-item label="集群加入令牌（K3S_TOKEN）">
          <n-input v-model:value="nodeToken" type="password" show-password-on="click" placeholder="K10...::server:..." />
        </n-form-item>
        <n-form-item label="新节点名称（可选，默认主机名）">
          <n-input v-model:value="nodeName" placeholder="例如 worker-bj-01" />
        </n-form-item>
        <n-form-item label="新节点公网 IP（可选，公网互联时建议填写）">
          <n-input v-model:value="nodeExternalIp" placeholder="例如 5.6.7.8" />
        </n-form-item>
      </div>

      <n-checkbox v-model:checked="useChinaMirror">
        使用国内镜像源加速（rancher-mirror.rancher.cn，推荐国内服务器勾选）
      </n-checkbox>
    </n-form>

    <div class="cmd-label">第 2 步：在待加入的新 Linux 服务器上以 root 权限执行</div>
    <div class="cmd-box cmd-box--multiline">
      <code>{{ joinCommand }}</code>
      <n-button size="tiny" type="primary" secondary @click="copyText(joinCommand, '节点加入命令')">
        一键复制
      </n-button>
    </div>

    <template #footer>
      <n-space justify="end">
        <n-button size="small" @click="emit('update:show', false)">关闭</n-button>
      </n-space>
    </template>
  </n-modal>
</template>

<style scoped>
.join-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 0 14px;
}

.cmd-label {
  margin: 14px 0 6px;
  font-size: 13px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.cmd-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 6px;
  border: 1px solid var(--arkade-border-color);
  background: var(--arkade-page-bg);
  font-family: var(--arkade-mono-font);
  font-size: 12px;
  word-break: break-all;
}

.cmd-box--multiline {
  align-items: flex-start;
}
</style>
