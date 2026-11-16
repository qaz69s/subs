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

let animTimer = 0
export function setTheme(mode) {
  // Cross-fade colours while switching (skipped for reduced motion via CSS).
  const root = document.documentElement
  root.classList.add('theme-anim')
  clearTimeout(animTimer)
  animTimer = setTimeout(() => root.classList.remove('theme-anim'), 400)
  themeMode.value = mode
  try { localStorage.setItem(KEY, mode) } catch { /* private mode */ }
  apply()
}

export function cycleTheme() {
  const order = ['system', 'light', 'dark']
  setTheme(order[(order.indexOf(themeMode.value) + 1) % order.length])
}
