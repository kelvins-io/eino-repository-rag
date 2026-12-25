<template>
  <el-container class="layout" :class="{ 'is-mobile': isMobile }">
    <el-aside v-if="!isMobile" width="220px" class="aside">
      <div class="brand">
        <div class="brand-mark"><BrandBook /></div>
        <div>
          <div class="brand-name">Eino RAG</div>
          <div class="brand-sub">{{ t('layout.brandSub') }}</div>
        </div>
      </div>
      <el-menu :default-active="active" router>
        <el-menu-item v-for="item in menus" :key="item.index" :index="item.index">
          <el-icon><component :is="item.icon" /></el-icon>
          <span>{{ item.label }}</span>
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

    <el-drawer
      v-model="navOpen"
      direction="ltr"
      size="280px"
      :with-header="false"
      append-to-body
      class="nav-drawer"
    >
      <div class="aside drawer-aside">
        <div class="brand">
          <div class="brand-mark"><BrandBook /></div>
          <div>
            <div class="brand-name">Eino RAG</div>
            <div class="brand-sub">{{ t('layout.brandSub') }}</div>
          </div>
        </div>
        <el-menu :default-active="active" router @select="navOpen = false">
          <el-menu-item v-for="item in menus" :key="item.index" :index="item.index">
            <el-icon><component :is="item.icon" /></el-icon>
            <span>{{ item.label }}</span>
          </el-menu-item>
        </el-menu>
      </div>
    </el-drawer>

    <el-container class="content">
      <header v-if="isMobile" class="mobile-topbar">
        <button
          type="button"
          class="icon-btn"
          :aria-label="t('layout.openMenu')"
          @click="navOpen = true"
        >
          <el-icon :size="22"><Menu /></el-icon>
        </button>
        <div class="mobile-brand">
          <div class="brand-mark sm"><BrandBook /></div>
          <span class="brand-name">Eino RAG</span>
        </div>
        <AccountMenu
          compact
          :name="displayName"
          :tenant-code="tenantCode"
          :health-ok="healthOk"
          @logout="logout"
        />
      </header>
      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChatDotRound, Collection, Menu, OfficeBuilding, User } from '@element-plus/icons-vue'
import AccountMenu from '@/components/AccountMenu.vue'
import BrandBook from '@/components/BrandBook.vue'
import { useIsMobile } from '@/composables/useBreakpoint'
import { api } from '@/api'
import { clearAuth, getAuthTenant, getAuthUser, isPlatformAdmin } from '@/utils/auth'

const { t } = useI18n()

const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const navOpen = ref(false)
const healthOk = ref(false)
let healthTimer

const user = getAuthUser()
const tenant = getAuthTenant()
const displayName = computed(() => user?.display_name || user?.username || t('layout.guest'))
const tenantCode = computed(() => tenant?.code || '-')
const canCreateTenant = computed(() => isPlatformAdmin())

const menus = computed(() => {
  const items = [
    { index: '/knowledge-bases', icon: Collection, label: t('nav.knowledgeBases') },
    { index: '/chat', icon: ChatDotRound, label: t('nav.chat') },
    { index: '/users', icon: User, label: t('nav.users') },
  ]
  if (canCreateTenant.value) {
    items.push(
      { index: '/tenant-manage', icon: OfficeBuilding, label: t('nav.tenantManage') },
      { index: '/tenants', icon: OfficeBuilding, label: t('nav.createTenant') },
    )
  }
  return items
})

const active = computed(() => {
  if (route.path.startsWith('/chat')) return '/chat'
  if (route.path.startsWith('/users')) return '/users'
  if (route.path.startsWith('/tenant-manage')) return '/tenant-manage'
  if (route.path.startsWith('/tenants')) return '/tenants'
  return '/knowledge-bases'
})

watch(
  () => route.path,
  () => {
    navOpen.value = false
  },
)

watch(isMobile, (mobile) => {
  if (!mobile) navOpen.value = false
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
  min-height: 100%;
  min-height: 100dvh;
  padding: 12px;
  gap: 12px;
  background: transparent;
}

.layout.is-mobile {
  flex-direction: column;
  padding: 0;
  gap: 0;
}

.content {
  min-width: 0;
  flex: 1;
  flex-direction: column;
}

.aside {
  position: sticky;
  top: 12px;
  align-self: flex-start;
  height: calc(100vh - 24px);
  height: calc(100dvh - 24px);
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

.drawer-aside {
  position: static;
  top: auto;
  height: 100%;
  border: none;
  border-radius: 0;
  box-shadow: none;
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
  background: linear-gradient(180deg, rgba(52, 211, 153, 0.2), rgba(5, 150, 105, 0.12));
  display: grid;
  place-items: center;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.5), 0 6px 14px rgba(16, 185, 129, 0.22);
}

.brand-mark.sm {
  width: 32px;
  height: 32px;
  border-radius: 16px;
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

.layout.is-mobile .main {
  padding: 8px 12px calc(12px + env(safe-area-inset-bottom));
}

.mobile-topbar {
  position: sticky;
  top: 0;
  z-index: 20;
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 56px;
  padding: calc(8px + env(safe-area-inset-top)) 12px 8px;
  background: var(--glass-bar);
  backdrop-filter: var(--glass-blur);
  -webkit-backdrop-filter: var(--glass-blur);
  border-bottom: 1px solid var(--glass-stroke);
}

.mobile-brand {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}

.icon-btn {
  width: 44px;
  height: 44px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border: none;
  border-radius: 22px;
  background: var(--glass-bg);
  color: var(--app-heading);
  cursor: pointer;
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

.drawer-aside :deep(.el-menu-item) {
  height: 44px;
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
