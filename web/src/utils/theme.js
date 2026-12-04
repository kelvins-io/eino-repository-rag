import { computed, ref, watch } from 'vue'

export const THEME_KEY = 'eino_rag_theme'
export const THEME_MODES = ['light', 'dark', 'system']

function readStoredTheme() {
  try {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved
  } catch {
    /* ignore */
  }
  return 'system'
}

export const themeMode = ref(readStoredTheme())

const systemDarkQuery = window.matchMedia('(prefers-color-scheme: dark)')
const systemPrefersDark = ref(systemDarkQuery.matches)

export const resolvedDark = computed(() => {
  if (themeMode.value === 'dark') return true
  if (themeMode.value === 'light') return false
  return systemPrefersDark.value
})

export function applyTheme() {
  const dark = resolvedDark.value
  document.documentElement.classList.toggle('dark', dark)
  document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
}

export function setAppTheme(mode) {
  if (mode !== 'light' && mode !== 'dark' && mode !== 'system') return
  themeMode.value = mode
  try {
    localStorage.setItem(THEME_KEY, mode)
  } catch {
    /* ignore */
  }
  applyTheme()
}

systemDarkQuery.addEventListener('change', (event) => {
  systemPrefersDark.value = event.matches
})

watch(resolvedDark, applyTheme)
applyTheme()
