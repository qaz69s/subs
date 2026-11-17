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

// Switching theme: a circle of the new colours grows out from the button that
// was tapped (View Transitions API, Chrome/Edge/Safari 18+). Browsers without
// it get a short colour cross-fade. Both are skipped for reduced motion.
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
const snapshot = () => document.documentElement.className + '|' + (document.documentElement.getAttribute('data-palette') || '')
let animTimer = 0

function switchWith(change, e) {
  const root = document.documentElement
  const before = snapshot()
  if (reduced.matches) { change(); apply(); return }
  if (document.startViewTransition) {
    // Nothing visible changes (e.g. 跟随系统 → 浅色 while the system is light): no animation.
    const x = e && e.clientX ? e.clientX : window.innerWidth / 2
    const y = e && e.clientY ? e.clientY : 0
    const r = Math.hypot(Math.max(x, window.innerWidth - x), Math.max(y, window.innerHeight - y))
    let changed = false
    // No per-element colour transitions while the snapshots are taken, so the
    // page underneath is already settled and nothing repaints at the end.
    root.classList.add('theme-switching')
    const vt = document.startViewTransition(() => { change(); apply(); changed = snapshot() !== before })
    vt.ready.then(() => {
      if (!changed) return
      // Even speed to the corners: a strong ease-out crawls over the last
      // stretch and reads as a hitch just before the screen fills.
      root.animate(
        { clipPath: [`circle(0px at ${x}px ${y}px)`, `circle(${r}px at ${x}px ${y}px)`] },
        { duration: 500, easing: 'cubic-bezier(0.4, 0, 0.55, 1)', fill: 'forwards', pseudoElement: '::view-transition-new(root)' },
      )
    }).catch(() => {})
    vt.finished.finally(() => root.classList.remove('theme-switching'))
    return
  }
  root.classList.add('theme-anim')
  clearTimeout(animTimer)
  animTimer = setTimeout(() => root.classList.remove('theme-anim'), 400)
  change()
  apply()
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
