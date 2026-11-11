import { ref } from 'vue'

const KEY = 'theme'
export const themeMode = ref(localStorage.getItem(KEY) || 'system')
const mq = window.matchMedia('(prefers-color-scheme: dark)')

function apply() {
  const dark = themeMode.value === 'dark' || (themeMode.value === 'system' && mq.matches)
  document.documentElement.classList.toggle('dark', dark)
}
mq.addEventListener('change', apply)
apply()

export function setTheme(mode) {
  themeMode.value = mode
  try { localStorage.setItem(KEY, mode) } catch { /* private mode */ }
  apply()
}

export function cycleTheme() {
  const order = ['system', 'light', 'dark']
  setTheme(order[(order.indexOf(themeMode.value) + 1) % order.length])
}
