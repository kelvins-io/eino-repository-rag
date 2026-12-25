<template>
  <div class="auth-page" :style="authPageStyle">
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
        <el-button
          type="primary"
          class="auth-submit"
          :loading="loading"
          :disabled="captchaVisible"
          native-type="submit"
        >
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

    <el-dialog
      v-model="captchaVisible"
      :title="t('auth.captchaTitle')"
      width="min(340px, calc(100vw - 32px))"
      align-center
      :show-close="false"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
      class="captcha-dialog"
    >
      <div class="captcha-body">
        <img :src="captchaImage" :alt="t('auth.captchaTitle')" class="captcha-image" />
        <p class="captcha-tip">{{ t('auth.captchaTip') }}</p>
      </div>
      <template #footer>
        <div class="captcha-footer">
          <div class="captcha-progress">
            <div class="captcha-progress-bar" :style="{ width: `${(countdown / CAPTCHA_SECONDS) * 100}%` }" />
          </div>
          <div class="captcha-footer-row">
            <span class="captcha-countdown">{{ t('auth.captchaCountdown', { seconds: countdown }) }}</span>
            <el-button text size="small" :disabled="loading" @click="cancelCaptcha">
              {{ t('auth.captchaCancel') }}
            </el-button>
          </div>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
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
const CAPTCHA_SECONDS = 30

const captchaImage = `${import.meta.env.BASE_URL}wxpay.jpeg`
const authPageStyle = { '--auth-bg': `url("${import.meta.env.BASE_URL}auth-bg.jpg")` }
const router = useRouter()
const route = useRoute()
const loading = ref(false)
const captchaVisible = ref(false)
const countdown = ref(CAPTCHA_SECONDS)
let captchaTimer = null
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

function stopCountdown() {
  if (captchaTimer !== null) {
    clearInterval(captchaTimer)
    captchaTimer = null
  }
}

function cancelCaptcha() {
  stopCountdown()
  captchaVisible.value = false
}

function startCaptcha() {
  if (captchaVisible.value || loading.value) return
  countdown.value = CAPTCHA_SECONDS
  captchaVisible.value = true
  stopCountdown()
  captchaTimer = setInterval(() => {
    countdown.value -= 1
    if (countdown.value > 0) return
    stopCountdown()
    login()
  }, 1000)
}

async function login() {
  loading.value = true
  captchaVisible.value = false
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

function onSubmit() {
  if (!form.tenant_id.trim()) {
    ElMessage.warning(t('auth.needTenantId'))
    return
  }
  if (!form.username.trim() || !form.password) {
    ElMessage.warning(t('auth.needCredentials'))
    return
  }
  startCaptcha()
}

onBeforeUnmount(stopCountdown)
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

<style>
.captcha-dialog .el-dialog__header {
  margin: 0;
  padding: 20px 20px 8px;
  text-align: center;
}

.captcha-dialog .el-dialog__title {
  font-size: 18px;
  font-weight: 600;
}

.captcha-dialog .el-dialog__body {
  padding: 12px 20px 0;
}

.captcha-dialog .el-dialog__footer {
  padding: 12px 20px 20px;
}

.captcha-body {
  text-align: center;
}

.captcha-image {
  display: block;
  width: 100%;
  max-width: 240px;
  max-height: 44vh;
  margin: 0 auto;
  object-fit: contain;
  border-radius: 12px;
}

.captcha-tip {
  margin: 12px 0 0;
  font-size: 13px;
  color: var(--app-muted, #909399);
}

.captcha-footer {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.captcha-progress {
  height: 4px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--app-border, #e4e7ed);
}

.captcha-progress-bar {
  height: 100%;
  border-radius: inherit;
  background: var(--app-brand, #409eff);
  transition: width 1s linear;
}

.captcha-footer-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.captcha-countdown {
  font-size: 13px;
  color: var(--app-muted, #909399);
}
</style>
