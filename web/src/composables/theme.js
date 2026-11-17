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

function applyState(mode, pal) {
  if (pal === 'indigo') document.documentElement.removeAttribute('data-palette')
  else document.documentElement.setAttribute('data-palette', pal)
  const dark = mode === 'dark' || (mode === 'system' && mq.matches)
  document.documentElement.classList.toggle('dark', dark)
}
function apply() { applyState(themeMode.value, palette.value) }
mq.addEventListener('change', apply)
apply()

// Switching theme: the browser snapshots the page before and after and
// cross-fades the two pictures (View Transitions). Only opacity and a tiny
// scale are animated, both run on the GPU compositor, so it stays at full
// frame rate on phones while the real content changes smoothly.
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
const snapshot = () => document.documentElement.className + '|' + (document.documentElement.getAttribute('data-palette') || '')

function switchWith(change, e) {
  const root = document.documentElement
  const before = snapshot()
  const prev = { mode: themeMode.value, palette: palette.value }
  change()
  apply()
  if (reduced.matches || snapshot() === before) return
  if (!document.startViewTransition) {
    root.classList.add('theme-anim')
    setTimeout(() => root.classList.remove('theme-anim'), 400)
    return
  }
  // Show the old colours for the "before" picture; the buttons already show the new choice.
  applyState(prev.mode, prev.palette)
  root.classList.add('theme-switching')
  const vt = document.startViewTransition(() => apply())
  vt.finished.finally(() => root.classList.remove('theme-switching'))
}

export function setTheme(mode, e) {
  if (mode === themeMode.value) return
  switchWith(() => {
    themeMode.value = mode
    try { localStorage.setItem(KEY, mode) } catch { /* private mode */ }
  }, e)
}

export function setPalette(id, e) {
  if (id === palette.value) return
  switchWith(() => {
    palette.value = id
    try { localStorage.setItem(PKEY, id) } catch { /* private mode */ }
  }, e)
}

export function cycleTheme(e) {
  const order = ['system', 'light', 'dark']
  setTheme(order[(order.indexOf(themeMode.value) + 1) % order.length], e)
}
