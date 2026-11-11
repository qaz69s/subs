// One shared tooltip for every element with data-tip. It is positioned with
// fixed coordinates and clamped to the viewport, so it can never cause
// horizontal overflow. Shown on hover (pointer devices) and keyboard focus.
let el = null
let timer = 0
let current = null

function ensure() {
  if (!el) {
    el = document.createElement('div')
    el.className = 'tooltip'
    el.setAttribute('role', 'tooltip')
    el.setAttribute('aria-hidden', 'true')
    document.body.appendChild(el)
  }
  return el
}

function show(target) {
  const text = target.getAttribute('data-tip')
  if (!text) return
  current = target
  clearTimeout(timer)
  timer = setTimeout(() => {
    if (current !== target || !document.body.contains(target)) return
    const t = ensure()
    t.textContent = text
    const r = target.getBoundingClientRect()
    const w = t.offsetWidth
    const h = t.offsetHeight
    const left = Math.min(Math.max(8, r.left + r.width / 2 - w / 2), window.innerWidth - w - 8)
    const top = r.top - h - 6 < 4 ? r.bottom + 6 : r.top - h - 6
    t.style.left = left + 'px'
    t.style.top = top + 'px'
    t.classList.add('show')
  }, 350)
}

function hide() {
  current = null
  clearTimeout(timer)
  if (el) el.classList.remove('show')
}

export function installTooltips() {
  const hover = window.matchMedia('(hover: hover)').matches
  if (hover) {
    document.addEventListener('pointerover', (e) => {
      const t = e.target.closest && e.target.closest('[data-tip]')
      if (t) show(t)
      else if (current) hide()
    })
  }
  document.addEventListener('focusin', (e) => {
    const t = e.target.closest && e.target.closest('[data-tip]')
    if (t && t.matches(':focus-visible')) show(t)
    else hide()
  })
  document.addEventListener('focusout', hide)
  document.addEventListener('pointerdown', hide, true)
  document.addEventListener('scroll', hide, true)
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape') hide() })
}
