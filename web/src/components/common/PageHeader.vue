<script setup lang="ts">
/**
 * 页面标题栏（通用）
 *
 * 返回操作紧邻标题；列表通过 toolbar 放置主操作，tools 收纳搜索和刷新。
 * 表单提交留在表单末尾，不放入页头。
 */
interface Props {
  title: string
  /** 副标题：一句说明当前页在展示什么 */
  subtitle?: string
  description?: string
}

withDefaults(defineProps<Props>(), {
  subtitle: ''
})
</script>

<template>
  <header class="page-header">
    <div class="page-header__row">
      <h1 class="page-header__title">{{ title }}</h1>
      <div v-if="$slots.actions" class="page-header__actions">
        <slot name="actions" />
      </div>
    </div>
    <p v-if="subtitle || description" class="page-header__subtitle">{{ subtitle || description }}</p>
    <div v-if="$slots.toolbar || $slots.tools" class="page-header__toolbar">
      <slot name="toolbar" />
      <div v-if="$slots.tools" class="page-header__tools"><slot name="tools" /></div>
    </div>
  </header>
</template>

<style scoped>
.page-header {
  margin-bottom: 20px;
  min-width: 0;
}

.page-header__row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 16px;
}

.page-header__toolbar {
  margin-top: 16px;
}

.page-header__tools {
  margin-inline-start: auto;
}

.page-header__title {
  margin: 0;
  font-size: clamp(21px, 1.8vw, 25px);
  font-weight: 600;
  line-height: 1.4;
  color: var(--arkade-text-primary);
}

.page-header__subtitle {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--arkade-text-tertiary);
}

.page-header__actions,
.page-header__toolbar,
.page-header__tools {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.page-header__title,
.page-header__subtitle {
  overflow-wrap: anywhere;
}

@media (max-width: 767.98px) {
  .page-header__tools {
    width: 100%;
    margin-top: 4px;
  }

  .page-header :deep(.n-button:not(.n-button--text-type)) {
    min-height: 44px;
  }
}
</style>
