<template>
  <div class="auth-page" :style="authPageStyle">
    <div class="auth-tools">
      <ThemeSwitch />
      <LanguageSwitch />
    </div>
    <div class="auth-card">
      <div class="auth-brand">EINO RAG</div>
      <h1>{{ t('auth.registerTitle') }}</h1>
      <p class="auth-hint">{{ t('auth.registerSub') }}</p>
      <el-form :model="form" @submit.prevent="onSubmit" label-position="top">
        <el-form-item :label="t('auth.tenantId')" required>
          <el-input v-model="form.tenant_id" :placeholder="t('auth.existingTenantPh')" autocomplete="organization" />
        </el-form-item>
        <el-form-item :label="t('auth.username')" required>
          <el-input v-model="form.username" :placeholder="t('auth.username')" autocomplete="username" />
        </el-form-item>
        <el-form-item :label="t('auth.displayName')">
          <el-input v-model="form.display_name" :placeholder="t('auth.optional')" />
        </el-form-item>
        <el-form-item :label="t('auth.password')" required>
          <el-input
            v-model="form.password"
            type="password"
            show-password
            :placeholder="t('auth.passwordMinPh')"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-form-item :label="t('auth.confirmPassword')" required>
          <el-input
            v-model="form.password2"
            type="password"
            show-password
            :placeholder="t('auth.confirmPasswordPh')"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-button type="primary" class="auth-submit" :loading="loading" native-type="submit">
          {{ t('auth.registerAndLogin') }}
        </el-button>
      </el-form>
      <div class="auth-footer">
        {{ t('auth.hasAccount') }}
        <router-link :to="loginLink">{{ t('auth.goLogin') }}</router-link>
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

const authPageStyle = { '--auth-bg': `url("${import.meta.env.BASE_URL}auth-bg.jpg")` }

const router = useRouter()
const route = useRoute()
const loading = ref(false)
const form = reactive({
  tenant_id: tenantIdFromQuery(route.query) || 'guest',
  username: '',
  display_name: '',
  password: '',
  password2: '',
})

const loginLink = computed(() => {
  const id = form.tenant_id.trim()
  if (!id) return '/login'
  return { path: '/login', query: { tenant_id: id } }
})

async function onSubmit() {
  if (!form.tenant_id.trim()) {
    ElMessage.warning(t('auth.needTenantId'))
    return
  }
  if (form.tenant_id.trim().toLowerCase() === 'default') {
    ElMessage.warning(t('auth.tenantNoRegister'))
    return
  }
  if (!form.username.trim()) {
    ElMessage.warning(t('auth.needUsername'))
    return
  }
  if (form.password.length < 6) {
    ElMessage.warning(t('auth.passwordMin'))
    return
  }
  if (form.password !== form.password2) {
    ElMessage.warning(t('auth.passwordMismatch'))
    return
  }
  loading.value = true
  try {
    const data = await api.register({
      tenant_id: form.tenant_id.trim(),
      username: form.username.trim(),
      password: form.password,
      display_name: form.display_name.trim(),
    })
    setAuth(data)
    ElMessage.success(t('auth.registerOk'))
    router.replace('/knowledge-bases')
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
  background-color: #0b1020;
  background-image:
    linear-gradient(180deg, rgba(6, 11, 26, 0.24), rgba(6, 11, 26, 0.46)),
    var(--auth-bg);
  background-repeat: no-repeat;
  background-position: center;
  background-size: cover;
  background-attachment: fixed;
}

.auth-card {
  width: 100%;
  max-width: 420px;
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
  color: rgba(255, 255, 255, 0.82);
  text-decoration: none;
  text-shadow: 0 1px 6px rgba(0, 0, 0, 0.55);
}

.contact:hover {
  color: #fff;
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

@media (max-width: 767px) {
  .auth-page {
    min-height: 100dvh;
    flex-direction: column;
    align-items: stretch;
    justify-content: flex-start;
    padding: calc(16px + env(safe-area-inset-top)) 16px calc(16px + env(safe-area-inset-bottom));
    background-attachment: scroll;
  }

  .auth-card {
    width: 100%;
    max-width: none;
    padding: 20px 16px 16px;
  }

  .auth-tools {
    position: static;
    align-self: flex-end;
    margin-bottom: 12px;
  }

  .auth-links {
    position: static;
    width: 100%;
    margin-top: 24px;
  }
}
</style>
