import { ref } from 'vue'

const KEY = 'theme'
export const themeMode = ref(localStorage.getItem(KEY) || 'system')
const mq = window.matchMedia('(prefers-color-scheme: dark)')

// Colour themes; swatch = [background, accent] shown in Settings.
export const palettes = [
  { id: 'indigo', swatch: ['#ffffff', '#4f46e5'] },
  { id: 'nord', swatch: ['#2e3440', '#88c0d0'] },
  { id: 'dracula', swatch: ['#282a36', '#bd93f9'] },
  { id: 'forest', swatch: ['#f6f8f6', '#15803d'] },
  { id: 'rose', swatch: ['#fdf8f9', '#e11d48'] },
  { id: 'amber', swatch: ['#fcfaf5', '#b45309'] },
]
const PKEY = 'palette'
const savedPalette = localStorage.getItem(PKEY)
export const palette = ref(palettes.some((p) => p.id === savedPalette) ? savedPalette : 'indigo')

function apply() {
  if (palette.value === 'indigo') document.documentElement.removeAttribute('data-palette')
  else document.documentElement.setAttribute('data-palette', palette.value)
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

export function setPalette(id) {
  const root = document.documentElement
  root.classList.add('theme-anim')
  clearTimeout(animTimer)
  animTimer = setTimeout(() => root.classList.remove('theme-anim'), 400)
  palette.value = id
  try { localStorage.setItem(PKEY, id) } catch { /* private mode */ }
  apply()
}

export function cycleTheme() {
  const order = ['system', 'light', 'dark']
  setTheme(order[(order.indexOf(themeMode.value) + 1) % order.length])
}
