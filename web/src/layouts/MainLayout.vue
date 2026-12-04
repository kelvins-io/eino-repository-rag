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
  background: transparent;
}

.aside {
  position: sticky;
  top: 0;
  align-self: flex-start;
  height: 100vh;
  background: var(--app-sidebar);
  color: var(--app-sidebar-text);
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--app-sidebar-border);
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
  border-radius: 10px;
  background: linear-gradient(135deg, #3b82f6, #0ea5e9);
  color: #fff;
  display: grid;
  place-items: center;
  font-weight: 700;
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
  border-top: 1px solid var(--app-sidebar-border);
}

.main {
  padding: 20px;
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

:deep(.el-menu-item:hover) {
  background: var(--app-menu-hover) !important;
}

:deep(.el-menu-item.is-active) {
  background: var(--app-menu-active) !important;
  font-weight: 600;
}
</style>
