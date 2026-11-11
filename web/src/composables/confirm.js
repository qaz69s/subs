import { reactive } from 'vue'

export const confirmState = reactive({ open: false, title: '', message: '', okText: '', danger: false, resolve: null })

// await confirm({ title, message, okText, danger }) -> true | false
export function confirm(opts) {
  return new Promise((resolve) => {
    Object.assign(confirmState, { title: '', okText: '', danger: false, ...opts, open: true, resolve })
  })
}

export function settle(v) {
  const r = confirmState.resolve
  confirmState.open = false
  confirmState.resolve = null
  if (r) r(v)
}
