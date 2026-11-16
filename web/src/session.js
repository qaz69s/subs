import { reactive } from 'vue'
import { api } from './api'
import { t } from './i18n'

export const session = reactive({ checked: false, loggedIn: false, username: '', version: '', siteName: t('app.name') })

export async function loadSession() {
  try {
    const s = await api.get('/auth/session')
    Object.assign(session, { loggedIn: !!s.authenticated, username: s.username || '', version: s.version || '', siteName: s.site_name || session.siteName })
  } catch {
    session.loggedIn = false
  }
  session.checked = true
}

export async function logout() {
  try { await api.post('/auth/logout') } catch { /* ignore */ }
  session.loggedIn = false
}
