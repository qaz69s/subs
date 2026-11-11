<script setup>
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Loader2, Sun, Moon, Monitor } from 'lucide-vue-next'
import { api } from '../api'
import { t } from '../i18n'
import { session, loadSession } from '../session'
import { themeMode, cycleTheme } from '../composables/theme'

const router = useRouter()
const route = useRoute()
const form = reactive({ username: '', password: '' })
const errors = reactive({ username: '', password: '' })
const error = ref('')
const busy = ref(false)
const icons = { system: Monitor, light: Sun, dark: Moon }

async function submit() {
  errors.username = form.username.trim() ? '' : t('login.usernameRequired')
  errors.password = form.password ? '' : t('login.passwordRequired')
  if (errors.username || errors.password) return
  busy.value = true
  error.value = ''
  try {
    await api.post('/auth/login', { username: form.username.trim(), password: form.password })
    session.checked = false
    await loadSession()
    const r = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') && !route.query.redirect.startsWith('//') ? route.query.redirect : '/'
    router.replace(r)
  } catch (e) {
    error.value = e.message || t('login.failed')
    form.password = ''
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="relative flex min-h-dvh items-center justify-center px-4 py-10">
    <button type="button" class="icon-btn absolute right-3 top-3" :aria-label="t('theme.toggle', { mode: t('theme.' + themeMode) })" @click="cycleTheme">
      <component :is="icons[themeMode]" class="size-4" />
    </button>
    <main class="w-full max-w-[360px]">
      <div class="mb-6 flex flex-col items-center text-center">
        <img src="/favicon.svg" alt="" class="mb-4 size-10" />
        <h1 class="text-xl font-semibold tracking-tight">{{ session.siteName }}</h1>
        <p class="mt-1 text-sm text-muted">{{ t('login.subtitle') }}</p>
      </div>
      <form class="card space-y-4 p-6" novalidate @submit.prevent="submit">
        <div v-if="error" role="alert" class="rounded-lg bg-bad-soft px-3 py-2 text-sm text-bad">{{ error }}</div>
        <div>
          <label class="label" for="username">{{ t('login.username') }}</label>
          <input id="username" v-model="form.username" class="input" autocomplete="username" autocapitalize="off" spellcheck="false" autofocus :aria-invalid="!!errors.username" aria-describedby="username-err" @input="errors.username = ''" />
          <p v-if="errors.username" id="username-err" class="field-error">{{ errors.username }}</p>
        </div>
        <div>
          <label class="label" for="password">{{ t('login.password') }}</label>
          <input id="password" v-model="form.password" type="password" class="input" autocomplete="current-password" :aria-invalid="!!errors.password" aria-describedby="password-err" @input="errors.password = ''" />
          <p v-if="errors.password" id="password-err" class="field-error">{{ errors.password }}</p>
        </div>
        <button type="submit" class="btn btn-primary w-full" :disabled="busy">
          <Loader2 v-if="busy" class="size-4 animate-spin" aria-hidden="true" />
          {{ busy ? t('login.submitting') : t('login.submit') }}
        </button>
      </form>
    </main>
  </div>
</template>
