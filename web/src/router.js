import { createRouter, createWebHistory } from 'vue-router'
import { session, loadSession } from './session'
import { t } from './i18n'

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

router.beforeEach(async (to) => {
  if (!session.checked) await loadSession()
  if (!to.meta.public && !session.loggedIn) return { name: 'login', query: to.fullPath !== '/' ? { redirect: to.fullPath } : {} }
  if (to.name === 'login' && session.loggedIn) return { path: '/' }
})

router.afterEach((to) => {
  document.title = `${t(to.meta.title || 'app.name')} · ${session.siteName}`
})
