<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import {
  NAlert,
  NButton,
  NCheckbox,
  NForm,
  NFormItem,
  NInput,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
} from 'naive-ui';
import {
  getTelemetryConfig,
  saveTelemetryConfig,
  type TelemetryConfigView,
  type TelemetryLogLevel,
} from '@/api/telemetry';
import { ApiError } from '@/types/api';

const levelOptions: { label: string; value: TelemetryLogLevel }[] = [
  { label: 'debug（调试及以上）', value: 'debug' },
  { label: 'info（常规及以上，推荐）', value: 'info' },
  { label: 'warn（警告及以上）', value: 'warn' },
  { label: 'error（仅错误）', value: 'error' },
];

function defaultState(): TelemetryConfigView {
  return {
    version: 0,
    endpoint: '',
    service_name: 'arkade-hub',
    stream_name: '',
    logs_enabled: false,
    logs_level: 'info',
    metrics_enabled: false,
    insecure_skip_verify: false,
    has_authorization: false,
  };
}

const state = ref<TelemetryConfigView>(defaultState());
const loaded = ref(false);
const authorization = ref('');
const clearAuthorization = ref(false);
const busy = ref(false);
const error = ref('');
const notice = ref('');

const activeSummary = computed(() => {
  if (!loaded.value || !state.value.endpoint.trim()) {
    return '未配置地址，上报已关闭';
  }
  const enabled: string[] = [];
  if (state.value.logs_enabled) enabled.push('Hub 日志');
  if (state.value.metrics_enabled) enabled.push('容器指标');
  if (enabled.length === 0) return '已填写地址，但两项开关均未开启';
  return `已启用：${enabled.join(' + ')}`;
});

function applyView(view: TelemetryConfigView) {
  state.value = { ...view };
  loaded.value = true;
  authorization.value = '';
  clearAuthorization.value = false;
}

async function load() {
  if (busy.value) return;
  busy.value = true;
  error.value = '';
  notice.value = '';
  try {
    applyView(await getTelemetryConfig());
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '读取可观测性配置失败';
  } finally {
    busy.value = false;
  }
}

async function save() {
  if (busy.value || !loaded.value) return;
  busy.value = true;
  error.value = '';
  notice.value = '';
  try {
    const updated = await saveTelemetryConfig({
      version: state.value.version,
      endpoint: state.value.endpoint.trim(),
      service_name: state.value.service_name.trim(),
      stream_name: state.value.stream_name.trim(),
      logs_enabled: state.value.logs_enabled,
      logs_level: state.value.logs_level,
      metrics_enabled: state.value.metrics_enabled,
      insecure_skip_verify: state.value.insecure_skip_verify,
      authorization: authorization.value.trim() || undefined,
      clear_authorization: clearAuthorization.value || undefined,
    });
    applyView(updated);
    notice.value = '可观测性上报设置已保存并立即生效';
  } catch (cause) {
    error.value =
      cause instanceof ApiError && cause.status === 409
        ? '配置版本冲突：其他管理员已修改配置。请先记录当前修改，再重新读取设置后重试。'
        : cause instanceof Error
          ? cause.message
          : '保存可观测性配置失败';
  } finally {
    busy.value = false;
  }
}

onMounted(load);
</script>

<template>
  <n-space vertical size="large">
    <n-alert type="info" title="OpenTelemetry（OTLP/HTTP）上报说明">
      保存后无需重启 Hub，配置好地址并开启对应开关即自动启动上报，清空地址或关闭开关即停止。
      适配 OpenObserve（如 <code>http://127.0.0.1:5080/api/default</code>）及标准 OTel Collector，服务端会自动拼接
      <code>/v1/logs</code> 与 <code>/v1/metrics</code>。
    </n-alert>

    <n-alert v-if="error" type="error">{{ error }}</n-alert>
    <n-alert v-if="notice" type="success">{{ notice }}</n-alert>

    <n-space align="center">
      <n-button :loading="busy" :disabled="busy" @click="load">重新读取设置</n-button>
      <n-tag v-if="loaded" :type="state.endpoint && (state.logs_enabled || state.metrics_enabled) ? 'success' : 'default'" size="small">
        {{ activeSummary }}
      </n-tag>
    </n-space>

    <n-form v-if="loaded" label-placement="top" @submit.prevent="save">
      <n-form-item label="OTLP/HTTP 基础地址">
        <n-input
          v-model:value="state.endpoint"
          placeholder="例如 http://127.0.0.1:5080/api/default（留空即关闭）"
          :disabled="busy"
        />
        <template #feedback>
          填写含组织前缀的基础地址（不要手写 /v1/logs 或 /v1/metrics 后缀）。留空保存将关闭全部上报。
        </template>
      </n-form-item>

      <n-form-item label="鉴权请求头（Authorization，可选）">
        <n-space vertical style="width: 100%">
          <n-input
            v-model:value="authorization"
            type="password"
            show-password-on="click"
            :placeholder="state.has_authorization ? '已加密保存，留空保持不变；输入新值将覆盖' : '例如 Basic cm9vdEBleGFtcGxlLmNvbTp...'"
            :disabled="busy || clearAuthorization"
          />
          <n-space v-if="state.has_authorization" align="center">
            <n-tag type="success" size="small">已配置鉴权</n-tag>
            <n-checkbox v-model:checked="clearAuthorization" :disabled="busy">清除已保存的鉴权请求头</n-checkbox>
          </n-space>
        </n-space>
        <template #feedback>
          凭据使用主密钥加密落库，不回显明文。更换 OTLP 地址时需重新填写或勾选清除。
        </template>
      </n-form-item>

      <n-form-item label="OpenObserve 日志流名称（stream-name，可选）">
        <n-input
          v-model:value="state.stream_name"
          placeholder="留空默认写入 default 流，例如 arkade-hub"
          :disabled="busy"
        />
      </n-form-item>

      <n-form-item label="服务名称（service.name）">
        <n-input v-model:value="state.service_name" placeholder="arkade-hub" :disabled="busy" />
      </n-form-item>

      <n-form-item label="上报 Hub 运行日志（Logs）">
        <n-switch v-model:value="state.logs_enabled" :disabled="busy" />
      </n-form-item>

      <n-form-item v-if="state.logs_enabled" label="日志最低上报级别">
        <n-select v-model:value="state.logs_level" :options="levelOptions" :disabled="busy" />
      </n-form-item>

      <n-form-item label="上报容器资源指标（Metrics）">
        <n-switch v-model:value="state.metrics_enabled" :disabled="busy" />
        <template #feedback>
          复用 Hub 现有监控采集周期（默认 30 秒），推送已接管容器的 CPU、内存、网络、磁盘 I/O 与运行状态，无需在各服务器额外安装 cAdvisor。
        </template>
      </n-form-item>

      <n-form-item label="跳过 HTTPS 证书校验（仅自签名采集器）">
        <n-switch v-model:value="state.insecure_skip_verify" :disabled="busy" />
      </n-form-item>

      <p>
        <n-button type="primary" attr-type="submit" :loading="busy" :disabled="busy">保存可观测性设置</n-button>
      </p>
    </n-form>
  </n-space>
</template>
