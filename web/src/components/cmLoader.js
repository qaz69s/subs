// Loads the CodeMirror bundle once; call early (on idle) to warm it.
let mod = null
export function loadEditor() { if (!mod) mod = import('./cmSetup.js'); return mod }
export function warmEditor() {
  const idle = window.requestIdleCallback || ((cb) => setTimeout(cb, 800))
  idle(() => loadEditor().catch(() => { mod = null }), { timeout: 3000 })
}
