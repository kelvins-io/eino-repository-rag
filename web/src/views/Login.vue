<template>
  <div class="auth-page">
    <div class="auth-tools">
      <ThemeSwitch />
      <LanguageSwitch />
    </div>
    <div class="auth-card">
      <div class="auth-brand">EINO RAG</div>
      <h1>{{ t('auth.loginTitle') }}</h1>
      <p class="auth-hint">{{ t('auth.loginSub') }}</p>
      <el-form :model="form" @submit.prevent="onSubmit" label-position="top">
        <el-form-item :label="t('auth.tenantId')" required>
          <el-input v-model="form.tenant_id" :placeholder="t('auth.tenantIdExample')" autocomplete="organization" />
        </el-form-item>
        <el-form-item :label="t('auth.username')" required>
          <el-input v-model="form.username" :placeholder="t('auth.username')" autocomplete="username" />
        </el-form-item>
        <el-form-item :label="t('auth.password')" required>
          <el-input
            v-model="form.password"
            type="password"
            show-password
            :placeholder="t('auth.password')"
            autocomplete="current-password"
          />
        </el-form-item>
        <el-button type="primary" class="auth-submit" :loading="loading" native-type="submit">
          {{ t('auth.loginTitle') }}
        </el-button>
      </el-form>
      <div class="auth-footer">
        {{ t('auth.noAccount') }}
        <router-link :to="registerLink">{{ t('auth.goRegister') }}</router-link>
      </div>
    </div>
    <div class="auth-links">
      <a class="contact" href="mailto:1225807604@qq.com">{{ t('auth.contact') }}1225807604@qq.com</a>
      <a
        class="contact"
        href="https://github.com/kelvins-io"
        target="_blank"
        rel="noopener noreferrer"
      >{{ t('auth.relatedSite') }}github.com/kelvins-io</a>
    </div>
  </div>
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import LanguageSwitch from '@/components/LanguageSwitch.vue'
import ThemeSwitch from '@/components/ThemeSwitch.vue'
import { api } from '@/api'
import { setAuth } from '@/utils/auth'
import { tenantIdFromQuery } from '@/utils/helpers'

const { t } = useI18n()

const DEMO_TENANT = 'guest'
const DEMO_USERNAME = 'guest'
const DEMO_PASSWORD = 'guest123'

const router = useRouter()
const route = useRoute()
const loading = ref(false)
const tenantId = tenantIdFromQuery(route.query) || DEMO_TENANT
const useDemo = tenantId.toLowerCase() === DEMO_TENANT
const form = reactive({
  tenant_id: tenantId,
  username: useDemo ? DEMO_USERNAME : '',
  password: useDemo ? DEMO_PASSWORD : '',
})

const registerLink = computed(() => {
  const id = form.tenant_id.trim()
  if (!id || id.toLowerCase() === 'default') return '/register'
  return { path: '/register', query: { tenant_id: id } }
})

async function onSubmit() {
  if (!form.tenant_id.trim()) {
    ElMessage.warning(t('auth.needTenantId'))
    return
  }
  if (!form.username.trim() || !form.password) {
    ElMessage.warning(t('auth.needCredentials'))
    return
  }
  loading.value = true
  try {
    const data = await api.login({
      tenant_id: form.tenant_id.trim(),
      username: form.username.trim(),
      password: form.password,
    })
    setAuth(data)
    ElMessage.success(t('auth.loginOk'))
    const redirect = route.query.redirect || '/knowledge-bases'
    router.replace(String(redirect))
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.auth-page {
  --bg: var(--app-bg);
  --panel: var(--app-surface);
  --line: var(--app-border);
  --text: var(--app-heading);
  --muted: var(--app-muted);
  --brand: var(--app-brand);

  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  position: relative;
  color: var(--text);
  background: transparent;
}

.auth-card {
  width: 100%;
  max-width: 400px;
  background: var(--glass-sheen);
  backdrop-filter: var(--glass-blur);
  -webkit-backdrop-filter: var(--glass-blur);
  border: 1px solid var(--glass-stroke);
  border-radius: var(--radius-panel);
  padding: 28px 28px 24px;
  box-shadow: var(--glass-edge), var(--glass-shadow);
}

.auth-brand {
  color: var(--brand);
  font-weight: 700;
  letter-spacing: 0.04em;
  margin-bottom: 12px;
}

.auth-card h1 {
  margin: 0 0 6px;
  font-size: 24px;
}

.auth-hint {
  margin: 0 0 20px;
  color: var(--muted);
  font-size: 14px;
}

.auth-submit {
  width: 100%;
}

.auth-footer {
  margin-top: 16px;
  text-align: center;
  color: var(--muted);
  font-size: 14px;
}

.auth-footer a {
  color: var(--brand);
  text-decoration: none;
}

.auth-links {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 24px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.contact {
  font-size: 13px;
  color: var(--muted);
  text-decoration: none;
}

.contact:hover {
  color: var(--brand);
}

.auth-tools {
  position: absolute;
  top: 20px;
  right: 20px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px;
  border-radius: 999px;
  background: var(--glass-bg);
  backdrop-filter: var(--glass-blur);
  -webkit-backdrop-filter: var(--glass-blur);
  border: 1px solid var(--glass-stroke);
  box-shadow: var(--glass-edge), var(--glass-shadow);
}
</style>
