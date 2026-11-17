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

// Switching theme: a disc in the new background colour grows from the button
// that was tapped, the page switches underneath it, then the disc fades away.
// Only transform and opacity are animated, so the GPU compositor runs it at
// full frame rate even on phones (clip-path reveals repaint every frame).
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
const snapshot = () => document.documentElement.className + '|' + (document.documentElement.getAttribute('data-palette') || '')
let busy = null

function switchWith(change, e) {
  const root = document.documentElement
  const before = snapshot()
  const prevState = { mode: themeMode.value, palette: palette.value }
  change()
  apply()
  const after = snapshot()
  if (reduced.matches || after === before || !root.animate) return
  // Read the new background, then show the old colours again while the disc grows.
  const bg = getComputedStyle(root).getPropertyValue('--bg').trim()
  // The buttons already show the new choice; only the page keeps the old colours for now.
  applyState(prevState.mode, prevState.palette)

  if (busy) busy.remove()
  const x = e && e.clientX ? e.clientX : window.innerWidth / 2
  const y = e && e.clientY ? e.clientY : 0
  const r = Math.ceil(Math.hypot(Math.max(x, window.innerWidth - x), Math.max(y, window.innerHeight - y)))
  const disc = document.createElement('div')
  disc.setAttribute('aria-hidden', 'true')
  Object.assign(disc.style, {
    position: 'fixed', left: x - r + 'px', top: y - r + 'px', width: 2 * r + 'px', height: 2 * r + 'px',
    borderRadius: '50%', background: bg, zIndex: 2147483647, pointerEvents: 'none',
    transform: 'scale(0)', willChange: 'transform, opacity',
  })
  document.body.appendChild(disc)
  busy = disc
  const grow = disc.animate([{ transform: 'scale(0)' }, { transform: 'scale(1)' }], { duration: 420, easing: 'cubic-bezier(0.4, 0, 0.2, 1)', fill: 'forwards' })
  grow.finished.then(() => {
    // Swap the page under the disc in one go (no per-element colour transitions).
    root.classList.add('theme-switching')
    apply()
    requestAnimationFrame(() => {
      root.classList.remove('theme-switching')
      disc.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 220, easing: 'ease-out', fill: 'forwards' })
        .finished.then(() => { disc.remove(); if (busy === disc) busy = null })
    })
  }).catch(() => { disc.remove() })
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
