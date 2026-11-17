// Loads the CodeMirror bundle once; call early (on idle) to warm it.
let mod = null
export let loadedEditor = null // the module itself once it has loaded
export function loadEditor() {
  if (!mod) mod = import('./cmSetup.js').then((m) => { loadedEditor = m; return m }, (e) => { mod = null; throw e })
  return mod
}
export function warmEditor() {
  const idle = window.requestIdleCallback || ((cb) => setTimeout(cb, 800))
  idle(() => loadEditor().catch(() => {}), { timeout: 3000 })
}
