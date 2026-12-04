<template>
  <el-dropdown trigger="click" @command="setAppTheme">
    <el-button size="small" :aria-label="t('theme.label')">
      <el-icon class="theme-icon">
        <component :is="currentIcon" />
      </el-icon>
      {{ currentLabel }}
      <el-icon class="el-icon--right"><ArrowDown /></el-icon>
    </el-button>
    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item
          v-for="item in items"
          :key="item.value"
          :command="item.value"
          :disabled="themeMode === item.value"
        >
          <el-icon class="theme-icon"><component :is="item.icon" /></el-icon>
          {{ t(item.labelKey) }}
        </el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, Monitor, Moon, Sunny } from '@element-plus/icons-vue'
import { setAppTheme, themeMode } from '@/utils/theme'

const { t } = useI18n()

const items = [
  { value: 'light', labelKey: 'theme.light', icon: Sunny },
  { value: 'dark', labelKey: 'theme.dark', icon: Moon },
  { value: 'system', labelKey: 'theme.system', icon: Monitor },
]

const currentIcon = computed(() => items.find((item) => item.value === themeMode.value)?.icon || Monitor)
const currentLabel = computed(() => {
  const item = items.find((entry) => entry.value === themeMode.value)
  return item ? t(item.labelKey) : t('theme.system')
})
</script>

<style scoped>
.theme-icon {
  margin-right: 4px;
  vertical-align: middle;
}
</style>
