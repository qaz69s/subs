import { reactive } from 'vue'

export const toasts = reactive([])
let seq = 0

export function toast(message, type = 'success', timeout = 3200) {
  const id = ++seq
  toasts.push({ id, message, type })
  if (timeout) setTimeout(() => dismiss(id), timeout)
  return id
}
toast.success = (m) => toast(m, 'success')
toast.error = (m) => toast(m, 'error', 6000)
toast.info = (m) => toast(m, 'info')

export function dismiss(id) {
  const i = toasts.findIndex((x) => x.id === id)
  if (i >= 0) toasts.splice(i, 1)
}
