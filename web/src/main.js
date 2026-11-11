import { createApp } from 'vue'
import './style.css'
import './composables/theme'
import App from './App.vue'
import { router } from './router'
import { setUnauthorizedHandler } from './api'
import { session } from './session'
import { installTooltips } from './composables/tooltip'

setUnauthorizedHandler(() => {
  if (!session.loggedIn) return
  session.loggedIn = false
  const cur = router.currentRoute.value
  if (cur.name !== 'login') router.replace({ name: 'login', query: { redirect: cur.fullPath } })
})

installTooltips()
createApp(App).use(router).mount('#app')
