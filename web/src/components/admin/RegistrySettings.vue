<script setup lang="ts">
import { onMounted, ref, shallowRef } from 'vue'
import { NAlert, NButton, NSpace, NTable, NTag } from 'naive-ui'
import { deleteRegistry, listRegistries } from '@/api/registries'
import { registryKindLabel, type ImageRegistry } from '@/types/registry'
import { confirmAction } from '@/utils/confirm'
import RegistryEditor from './RegistryEditor.vue'

const registries = shallowRef<ImageRegistry[]>([])
const selected = shallowRef<ImageRegistry | null>(null)
const showEditor = ref(false)
const busy = ref(false)
const error = ref('')

async function load(): Promise<void> {
  error.value = ''
  try {
    registries.value = await listRegistries()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '读取镜像仓库列表失败'
  }
}

function openEditor(item: ImageRegistry | null): void {
  selected.value = item
  showEditor.value = true
}

async function remove(item: ImageRegistry): Promise<void> {
  if (
    busy.value ||
    !(await confirmAction({
      title: '删除镜像仓库授权？',
      content: `删除「${item.name}」（${item.server_address}）后，后续拉取该仓库私有镜像或编排更新将不再自动附带凭据。`,
      danger: true
    }))
  ) {
    return
  }
  busy.value = true
  error.value = ''
  try {
    await deleteRegistry(item.id)
    await load()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '删除镜像仓库失败'
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <n-space vertical>
    <n-space>
      <n-button :disabled="busy" @click="load">刷新列表</n-button>
      <n-button type="primary" :disabled="busy" @click="openEditor(null)">新增镜像仓库</n-button>
    </n-space>

    <n-alert v-if="error" type="error">{{ error }}</n-alert>

    <n-alert type="info">
      凭据在 Hub 端使用主密钥加密保存，永不回显给浏览器，也不持久化写入受管服务器。每次拉取镜像或编排更新时按需短期下发，使用完毕立即销毁并在操作审计留痕。
    </n-alert>

    <n-table>
      <thead>
        <tr>
          <th>名称</th>
          <th>类型</th>
          <th>仓库地址</th>
          <th>认证</th>
          <th>前缀映射</th>
          <th>状态</th>
          <th>操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="registries.length === 0">
          <td colspan="7" style="text-align: center; color: var(--n-text-color-3)">
            暂未配置镜像仓库。添加后，全部受管服务器拉取私有镜像时将自动免登录认证。
          </td>
        </tr>
        <tr v-for="item in registries" :key="item.id">
          <td>{{ item.name }}</td>
          <td>{{ registryKindLabel(item.kind) }}</td>
          <td><code>{{ item.server_address }}</code></td>
          <td>
            <span v-if="item.has_password">{{ item.username }}（已保存密文）</span>
            <span v-else>无凭据</span>
          </td>
          <td>
            <code v-if="item.rewrite_prefix">{{ item.rewrite_prefix }} → {{ item.rewrite_target }}</code>
            <span v-else>-</span>
          </td>
          <td>
            <n-tag :type="item.enabled ? 'success' : 'default'" size="small" :bordered="false">
              {{ item.enabled ? '已启用' : '已停用' }}
            </n-tag>
          </td>
          <td>
            <n-space>
              <n-button size="small" :disabled="busy" @click="openEditor(item)">编辑</n-button>
              <n-button size="small" type="error" :disabled="busy" @click="remove(item)">删除</n-button>
            </n-space>
          </td>
        </tr>
      </tbody>
    </n-table>

    <registry-editor v-model:show="showEditor" :registry="selected" @saved="load" />
  </n-space>
</template>
