<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="brand">
        <div class="brand-mark">E</div>
        <div>
          <div class="brand-name">Eino RAG</div>
          <div class="brand-sub">{{ t('layout.brandSub') }}</div>
        </div>
      </div>
      <el-menu :default-active="active" router>
        <el-menu-item index="/knowledge-bases">
          <el-icon><Collection /></el-icon>
          <span>{{ t('nav.knowledgeBases') }}</span>
        </el-menu-item>
        <el-menu-item index="/chat">
          <el-icon><ChatDotRound /></el-icon>
          <span>{{ t('nav.chat') }}</span>
        </el-menu-item>
        <el-menu-item index="/users">
          <el-icon><User /></el-icon>
          <span>{{ t('nav.users') }}</span>
        </el-menu-item>
        <el-menu-item v-if="canCreateTenant" index="/tenant-manage">
          <el-icon><OfficeBuilding /></el-icon>
          <span>{{ t('nav.tenantManage') }}</span>
        </el-menu-item>
        <el-menu-item v-if="canCreateTenant" index="/tenants">
          <el-icon><OfficeBuilding /></el-icon>
          <span>{{ t('nav.createTenant') }}</span>
        </el-menu-item>
      </el-menu>
      <div class="account-dock">
        <AccountMenu
          :name="displayName"
          :tenant-code="tenantCode"
          :health-ok="healthOk"
          @logout="logout"
        />
      </div>
    </el-aside>

    <el-container>
      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AccountMenu from '@/components/AccountMenu.vue'
import { api } from '@/api'
import { clearAuth, getAuthTenant, getAuthUser, isPlatformAdmin } from '@/utils/auth'

const { t } = useI18n()

const route = useRoute()
const router = useRouter()
const healthOk = ref(false)
let healthTimer

const user = getAuthUser()
const tenant = getAuthTenant()
const displayName = computed(() => user?.display_name || user?.username || t('layout.guest'))
const tenantCode = computed(() => tenant?.code || '-')
const canCreateTenant = computed(() => isPlatformAdmin())

const active = computed(() => {
  if (route.path.startsWith('/chat')) return '/chat'
  if (route.path.startsWith('/users')) return '/users'
  if (route.path.startsWith('/tenant-manage')) return '/tenant-manage'
  if (route.path.startsWith('/tenants')) return '/tenants'
  return '/knowledge-bases'
})

function logout() {
  clearAuth()
  router.replace('/login')
}

async function checkHealth() {
  try {
    await api.health()
    healthOk.value = true
  } catch {
    healthOk.value = false
  }
}

onMounted(() => {
  checkHealth()
  healthTimer = setInterval(checkHealth, 30000)
})

onUnmounted(() => {
  if (healthTimer) clearInterval(healthTimer)
})
</script>

<style scoped>
.layout {
  min-height: 100vh;
  padding: 12px;
  gap: 12px;
  background: transparent;
}

.aside {
  position: sticky;
  top: 12px;
  align-self: flex-start;
  height: calc(100vh - 24px);
  background: var(--glass-sheen);
  backdrop-filter: var(--glass-blur);
  -webkit-backdrop-filter: var(--glass-blur);
  color: var(--app-sidebar-text);
  display: flex;
  flex-direction: column;
  border: 1px solid var(--glass-stroke);
  border-radius: var(--radius-panel);
  box-shadow: var(--glass-edge), var(--glass-shadow);
  overflow: hidden;
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 20px 16px;
}

.brand-mark {
  width: 36px;
  height: 36px;
  border-radius: 18px;
  background: linear-gradient(180deg, #6aa2ff, #2563eb);
  color: #fff;
  display: grid;
  place-items: center;
  font-weight: 700;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.5), 0 6px 14px rgba(37, 99, 235, 0.28);
}

.brand-name {
  font-weight: 650;
  color: var(--app-heading);
}

.brand-sub {
  font-size: 12px;
  color: var(--app-faint);
}

.account-dock {
  margin-top: auto;
  padding: 8px 12px 12px;
  border-top: 1px solid var(--glass-stroke);
  background: var(--glass-bar);
}

.main {
  padding: 8px 8px 8px 4px;
  background: transparent;
}

:deep(.el-container) {
  background: transparent;
}

:deep(.el-menu) {
  flex: 1;
  min-height: 0;
  overflow: auto;
  border-right: none;
  background: transparent;
  --el-menu-bg-color: transparent;
  --el-menu-text-color: var(--app-sidebar-text);
  --el-menu-hover-text-color: var(--app-sidebar-active);
  --el-menu-active-color: var(--app-sidebar-active);
  --el-menu-hover-bg-color: var(--app-menu-hover);
}

:deep(.el-menu-item) {
  height: 40px;
  margin: 2px 10px;
  border-radius: var(--radius-control);
  transition:
    background var(--motion) var(--ease-glass),
    color var(--motion) var(--ease-glass),
    transform var(--motion) var(--ease-glass);
}

:deep(.el-menu-item:hover) {
  background: var(--app-menu-hover) !important;
}

:deep(.el-menu-item:active) {
  transform: scale(0.98);
}

:deep(.el-menu-item.is-active) {
  background: var(--app-menu-active) !important;
  color: var(--app-sidebar-active) !important;
  font-weight: 600;
  box-shadow: inset 0 1px 0 var(--glass-specular), 0 1px 2px rgba(15, 23, 42, 0.04);
}
</style>
