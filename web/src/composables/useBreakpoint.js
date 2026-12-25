import { onMounted, onUnmounted, ref } from 'vue'

const MOBILE_QUERY = '(max-width: 767px)'

export function useIsMobile() {
  const isMobile = ref(
    typeof window !== 'undefined' ? window.matchMedia(MOBILE_QUERY).matches : false,
  )

  let media

  function onChange(event) {
    isMobile.value = event.matches
  }

  onMounted(() => {
    media = window.matchMedia(MOBILE_QUERY)
    isMobile.value = media.matches
    media.addEventListener('change', onChange)
  })

  onUnmounted(() => {
    media?.removeEventListener('change', onChange)
  })

  return isMobile
}
