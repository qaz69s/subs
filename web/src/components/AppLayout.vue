<script setup>
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { LayoutDashboard, Server, Link2, FileCode2, Settings, LogOut, Sun, Moon, Monitor } from 'lucide-vue-next'
import { t } from '../i18n'
import { themeMode, cycleTheme } from '../composables/theme'
import { session, logout } from '../session'

const route = useRoute()
const router = useRouter()
const items = [
  { to: '/', name: 'dashboard', icon: LayoutDashboard },
  { to: '/nodes', name: 'nodes', icon: Server },
  { to: '/subs', name: 'subs', icon: Link2 },
  { to: '/templates', name: 'templates', icon: FileCode2 },
  { to: '/settings', name: 'settings', icon: Settings },
]
const active = (it) => (it.to === '/' ? route.path === '/' : route.path.startsWith(it.to))
const themeIcon = computed(() => ({ system: Monitor, light: Sun, dark: Moon })[themeMode.value])
const themeLabel = computed(() => t('theme.toggle', { mode: t('theme.' + themeMode.value) }))

async function doLogout() {
  await logout()
  router.replace('/login')
}
</script>

<template>
  <a href="#main" class="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[70] focus:rounded-lg focus:bg-surface focus:px-3 focus:py-2 focus:shadow">{{ t('app.skip') }}</a>
  <div class="min-h-dvh md:pl-56">
    <!-- Desktop sidebar -->
    <aside class="fixed inset-y-0 left-0 z-30 hidden w-56 flex-col border-r border-line bg-surface md:flex">
      <div class="flex h-14 items-center gap-2.5 px-4">
        <img src="/favicon.svg" alt="" class="size-6" />
        <span class="truncate text-sm font-semibold tracking-tight">{{ session.siteName }}</span>
      </div>
      <nav class="flex-1 space-y-0.5 px-2 py-2" :aria-label="t('nav.menu')">
        <RouterLink v-for="it in items" :key="it.to" :to="it.to"
          class="nav-item relative flex h-9 items-center gap-2.5 rounded-lg px-2.5 text-sm font-medium transition-colors"
          :class="active(it) ? 'bg-hover text-fg' : 'text-muted hover:bg-hover hover:text-fg'"
          :aria-current="active(it) ? 'page' : undefined">
          <span class="nav-bar" :class="{ on: active(it) }" aria-hidden="true" />
          <component :is="it.icon" class="size-4 transition-transform duration-200" :class="active(it) ? 'text-accent-text' : ''" aria-hidden="true" />
          {{ t('nav.' + it.name) }}
          <span v-if="it.name === 'settings' && session.updateAvailable" class="ml-auto size-2 rounded-full bg-bad" :aria-label="t('update.badge')" />
        </RouterLink>
      </nav>
      <RouterLink v-if="session.version" to="/settings" class="flex items-center gap-1.5 px-4 pb-2 text-[11px] text-subtle mono">v{{ session.version }}<span v-if="session.updateAvailable" class="size-1.5 rounded-full bg-bad" :aria-label="t('update.badge')" /></RouterLink>
      <div class="border-t border-line p-2">
        <div class="flex items-center gap-1 px-1">
          <span class="min-w-0 flex-1 truncate px-1.5 text-xs text-muted">{{ session.username }}</span>
          <button type="button" class="icon-btn" :data-tip="t('theme.' + themeMode)" :aria-label="themeLabel" @click="cycleTheme"><component :is="themeIcon" class="size-4" /></button>
          <button type="button" class="icon-btn" :data-tip="t('nav.logout')" :aria-label="t('nav.logout')" @click="doLogout"><LogOut class="size-4" /></button>
        </div>
      </div>
    </aside>

    <!-- Mobile top bar -->
    <header class="sticky top-0 z-30 flex h-12 items-center gap-2 border-b border-line bg-surface/90 px-3 backdrop-blur md:hidden">
      <img src="/favicon.svg" alt="" class="size-5" />
      <span class="min-w-0 flex-1 truncate text-sm font-semibold">{{ session.siteName }}</span>
      <button type="button" class="icon-btn" :aria-label="themeLabel" @click="cycleTheme"><component :is="themeIcon" class="size-4" /></button>
      <button type="button" class="icon-btn" :aria-label="t('nav.logout')" @click="doLogout"><LogOut class="size-4" /></button>
    </header>

    <main id="main" tabindex="-1" class="mx-auto w-full max-w-[1400px] px-3 pb-24 pt-4 outline-none sm:px-6 md:pb-10 md:pt-6 lg:px-8">
      <slot />
    </main>

    <!-- Mobile bottom navigation -->
    <nav class="fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 border-t border-line bg-surface/95 pb-[env(safe-area-inset-bottom)] backdrop-blur md:hidden" :aria-label="t('nav.menu')">
      <RouterLink v-for="it in items" :key="it.to" :to="it.to"
        class="flex h-14 min-w-0 flex-col items-center justify-center gap-0.5 text-[11px] font-medium"
        :class="active(it) ? 'text-accent-text' : 'text-muted'"
        :aria-current="active(it) ? 'page' : undefined">
        <span class="relative">
          <component :is="it.icon" class="size-5 transition-transform duration-200" :class="active(it) ? 'scale-110' : ''" aria-hidden="true" />
          <span v-if="it.name === 'settings' && session.updateAvailable" class="absolute -right-1 -top-0.5 size-2 rounded-full bg-bad ring-2 ring-surface" :aria-label="t('update.badge')" />
        </span>
        <span class="truncate">{{ t('nav.' + it.name) }}</span>
      </RouterLink>
    </nav>
  </div>
</template>
