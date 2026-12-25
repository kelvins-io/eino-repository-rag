<template>
  <el-popover
    :placement="compact ? 'bottom-end' : 'top-start'"
    trigger="click"
    :width="240"
    :offset="8"
    :show-arrow="false"
    popper-class="account-popper"
  >
    <template #reference>
      <button type="button" class="account" :class="{ compact }" :aria-label="t('layout.account')">
        <span class="avatar" aria-hidden="true">{{ initial }}</span>
        <span class="account-text">
          <span class="account-name">{{ name }}</span>
          <span class="account-sub">
            <i class="dot" :class="healthOk ? 'is-ok' : 'is-down'" />
            <span class="account-sub-text">{{ t('layout.tenant', { code: tenantCode }) }}</span>
          </span>
        </span>
      </button>
    </template>

    <div class="who">
      <div class="who-name">{{ name }}</div>
      <div class="who-meta">
        <span>{{ t('layout.tenant', { code: tenantCode }) }}</span>
        <span class="who-status">
          <i class="dot" :class="healthOk ? 'is-ok' : 'is-down'" />
          {{ healthOk ? t('layout.apiOk') : t('layout.apiDown') }}
        </span>
      </div>
    </div>

    <div class="field-label">{{ t('theme.label') }}</div>
    <button
      v-for="item in themes"
      :key="item.value"
      type="button"
      class="row"
      :class="{ 'is-active': themeMode === item.value }"
      :aria-pressed="themeMode === item.value"
      @click="setAppTheme(item.value)"
    >
      <el-icon><component :is="item.icon" /></el-icon>
      <span>{{ t(item.labelKey) }}</span>
      <el-icon v-if="themeMode === item.value" class="check"><Check /></el-icon>
    </button>

    <div class="field-label">{{ t('layout.language') }}</div>
    <button
      v-for="item in LOCALES"
      :key="item.value"
      type="button"
      class="row"
      :class="{ 'is-active': locale === item.value }"
      :aria-pressed="locale === item.value"
      @click="setAppLocale(item.value)"
    >
      <span>{{ item.label }}</span>
      <el-icon v-if="locale === item.value" class="check"><Check /></el-icon>
    </button>

    <button type="button" class="logout" @click="emit('logout')">
      {{ t('layout.logout') }}
    </button>
  </el-popover>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Monitor, Moon, Sunny } from '@element-plus/icons-vue'
import { LOCALES, setAppLocale } from '@/i18n'
import { setAppTheme, themeMode } from '@/utils/theme'

const props = defineProps({
  name: { type: String, required: true },
  tenantCode: { type: String, required: true },
  healthOk: { type: Boolean, required: true },
  compact: { type: Boolean, default: false },
})

const emit = defineEmits(['logout'])
const { t, locale } = useI18n()

const themes = [
  { value: 'light', labelKey: 'theme.light', icon: Sunny },
  { value: 'dark', labelKey: 'theme.dark', icon: Moon },
  { value: 'system', labelKey: 'theme.system', icon: Monitor },
]

const initial = computed(() => {
  const value = props.name.trim()
  return value ? value.slice(0, 1).toUpperCase() : '?'
})
</script>

<style scoped>
.account {
  width: 100%;
  min-height: 44px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 8px;
  border: none;
  border-radius: var(--radius-control);
  background: transparent;
  color: inherit;
  cursor: pointer;
  text-align: left;
  font: inherit;
  transition: background var(--motion) var(--ease-glass), transform var(--motion) var(--ease-glass);
}

.account:hover,
.account[aria-expanded='true'] {
  background: var(--app-menu-hover);
}

.account:active {
  transform: scale(0.98);
}

.account.compact {
  width: 44px;
  height: 44px;
  min-height: 44px;
  justify-content: center;
  padding: 0;
  border-radius: 22px;
}

.account.compact .account-text {
  display: none;
}

.avatar {
  width: 32px;
  height: 32px;
  border-radius: 16px;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 4px 10px rgba(37, 99, 235, 0.25);
  flex-shrink: 0;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, #3b82f6, #0ea5e9);
  color: #fff;
  font-size: 14px;
  font-weight: 700;
}

.account-text {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.account-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  font-weight: 650;
  color: var(--app-heading);
}

.account-sub,
.who-status {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--app-faint);
  font-size: 12px;
}

.account-sub-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dot {
  width: 6px;
  height: 6px;
  border-radius: 3px;
  flex-shrink: 0;
}

.dot.is-ok {
  background: var(--el-color-success);
}

.dot.is-down {
  background: var(--el-color-danger);
}

.who {
  padding: 2px 8px 10px;
  margin-bottom: 4px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.who-name {
  font-weight: 650;
  color: var(--el-text-color-primary);
}

.who-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 10px;
  margin-top: 4px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.field-label {
  margin: 8px 8px 2px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.row,
.logout {
  width: 100%;
  min-height: 36px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 8px;
  border: none;
  border-radius: var(--radius-control);
  background: transparent;
  color: var(--el-text-color-regular);
  cursor: pointer;
  text-align: left;
  font: inherit;
  font-size: 13px;
  transition: background var(--motion) var(--ease-glass), color var(--motion) var(--ease-glass);
}

.row:hover,
.logout:hover {
  background: var(--el-fill-color-light);
}

.row.is-active {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
  font-weight: 600;
}

.check {
  margin-left: auto;
}

.logout {
  margin-top: 6px;
  color: var(--el-color-danger);
}
</style>
