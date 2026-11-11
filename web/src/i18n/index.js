import zhCN from './zh-CN.js'

const locales = { 'zh-CN': zhCN }
let current = locales['zh-CN']

export function setLocale(name) {
  if (locales[name]) current = locales[name]
}

// t('nodes.title') or t('common.selected', { n: 3 }); returns the key when missing.
export function t(key, params) {
  let v = key.split('.').reduce((o, k) => (o && o[k] !== undefined ? o[k] : undefined), current)
  if (typeof v !== 'string') return key
  if (params) {
    v = v.replace(/\{(\w+)\}/g, (m, k) => (params[k] !== undefined ? String(params[k]) : m))
  }
  return v
}
