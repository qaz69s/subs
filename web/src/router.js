import { createRouter, createWebHistory } from 'vue-router'
import { session, loadSession } from './session'
import { t } from './i18n'
import { api, peek } from './api'

const routes = [
  { path: '/login', name: 'login', component: () => import('./views/Login.vue'), meta: { public: true, title: 'login.title' } },
  { path: '/', name: 'dashboard', component: () => import('./views/Dashboard.vue'), meta: { title: 'dashboard.title' } },
  { path: '/nodes', name: 'nodes', component: () => import('./views/Nodes.vue'), meta: { title: 'nodes.title' } },
  { path: '/subs', name: 'subs', component: () => import('./views/Subs.vue'), meta: { title: 'subs.title' } },
  { path: '/templates', name: 'templates', component: () => import('./views/Templates.vue'), meta: { title: 'templates.title' } },
  { path: '/templates/:id', name: 'template-edit', component: () => import('./views/TemplateEdit.vue'), meta: { title: 'templates.editorTitle' } },
  { path: '/settings', name: 'settings', component: () => import('./views/Settings.vue'), meta: { title: 'settings.title' } },
  { path: '/:pathMatch(.*)*', name: 'notfound', component: () => import('./views/NotFound.vue'), meta: { title: 'errors.notFound' } },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

// Fetch the session and the page's code at the same time instead of one after the other.
function preload(to) {
  return Promise.all(to.matched.map((r) => r.components?.default).filter((c) => typeof c === 'function').map((f) => f().catch(() => {})))
}

let sessionPromise = null
export function startSession() { if (!sessionPromise) sessionPromise = loadSession(); return sessionPromise }

router.beforeEach(async (to) => {
  if (!session.checked) await Promise.all([startSession(), preload(to)])
  if (!to.meta.public && !session.loggedIn) return { name: 'login', query: to.fullPath !== '/' ? { redirect: to.fullPath } : {} }
  if (to.name === 'login' && session.loggedIn) return { path: '/' }
})

// After the first page is up, fetch the other pages' code quietly so later clicks are instant.
let warmed = false
function warm() {
  if (warmed) return
  warmed = true
  const idle = window.requestIdleCallback || ((cb) => setTimeout(cb, 1200))
  idle(() => {
    routes.forEach((r) => { if (typeof r.component === 'function') r.component().catch(() => {}) })
    // Small lists that dialogs open with; cached so they appear fully formed.
    for (const p of ['/sources', '/settings']) if (!peek(p)) api.get(p).catch(() => {})
  })
}

router.afterEach((to) => {
  if (session.loggedIn) warm()
  document.title = `${t(to.meta.title || 'app.name')} · ${session.siteName}`
})
