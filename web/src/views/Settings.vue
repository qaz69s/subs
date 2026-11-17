<script setup>
import { onMounted, reactive, ref } from 'vue'
import { Download, Upload, Loader2 } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { session } from '../session'
import UpdatePanel from '../components/UpdatePanel.vue'
import { themeMode, setTheme, palette, palettes, setPalette } from '../composables/theme'

const loading = ref(true)
const saving = ref(false)
const s = reactive({ site_name: '', public_base_url: '', update_interval_hours: 24, log_retention: 1000, sync_interval_minutes: 360, env_base_url: '' })
const errors = reactive({})
const pw = reactive({ old: '', next: '', confirm: '' })
const pwErrors = reactive({})
const pwBusy = ref(false)
const fileInput = ref(null)
const importing = ref(false)

{ const c = peek('/settings'); if (c) { Object.assign(s, c); loading.value = false } }
onMounted(async () => {
  try {
    Object.assign(s, await api.get('/settings'))
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
})

function intIn(v, min, max, allowZero = false) {
  const n = Number(v)
  if (!Number.isInteger(n)) return t('settings.invalidNumber')
  if (allowZero && n === 0) return ''
  if (n < min || n > max) return t('settings.rangeError', { min, max })
  return ''
}

async function saveSettings() {
  Object.keys(errors).forEach((k) => delete errors[k])
  if (!s.site_name.trim()) errors.site_name = t('settings.rangeError', { min: 1, max: 64 })
  if (s.public_base_url.trim() && !/^https?:\/\/[^\s/?#]+(\/[^\s?#]*)?$/i.test(s.public_base_url.trim())) errors.public_base_url = t('settings.urlInvalid')
  const e1 = intIn(s.update_interval_hours, 1, 168); if (e1) errors.update_interval_hours = e1
  const e2 = intIn(s.log_retention, 100, 100000); if (e2) errors.log_retention = e2
  const e3 = intIn(s.sync_interval_minutes, 5, 10080, true); if (e3) errors.sync_interval_minutes = e3
  if (Object.keys(errors).length) return
  saving.value = true
  try {
    const r = await api.patch('/settings', {
      site_name: s.site_name.trim(), public_base_url: s.public_base_url.trim(),
      update_interval_hours: Number(s.update_interval_hours), log_retention: Number(s.log_retention), sync_interval_minutes: Number(s.sync_interval_minutes),
    })
    Object.assign(s, r)
    session.siteName = r.site_name
    toast.success(t('common.saved'))
  } catch (e) { toast.error(e.message) } finally { saving.value = false }
}

async function changePassword() {
  Object.keys(pwErrors).forEach((k) => delete pwErrors[k])
  if (!pw.old) pwErrors.old = t('login.passwordRequired')
  if (pw.next.length < 8) pwErrors.next = t('settings.passwordTooShort')
  else if (pw.next !== pw.confirm) pwErrors.confirm = t('settings.passwordMismatch')
  if (Object.keys(pwErrors).length) return
  pwBusy.value = true
  try {
    await api.post('/auth/password', { old_password: pw.old, new_password: pw.next })
    Object.assign(pw, { old: '', next: '', confirm: '' })
    toast.success(t('settings.passwordChanged'))
  } catch (e) {
    if (e.code === 'bad_old_password') pwErrors.old = e.message
    else pwErrors.next = e.message
  } finally { pwBusy.value = false }
}

async function doExport() {
  try {
    const res = await api.raw('GET', '/export')
    const blob = await res.blob()
    const cd = res.headers.get('content-disposition') || ''
    const m = cd.match(/filename\*=UTF-8''([^;]+)/)
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = m ? decodeURIComponent(m[1]) : 'clash-sub-backup.json'
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  } catch (e) { toast.error(e.message) }
}

async function onFile(ev) {
  const file = ev.target.files[0]
  ev.target.value = ''
  if (!file) return
  const ok = await confirm({ title: t('settings.importTitle'), message: t('settings.importConfirm', { name: file.name }), okText: t('settings.import'), danger: true })
  if (!ok) return
  importing.value = true
  try {
    const text = await file.text()
    const r = await api.post('/import', text)
    toast.success(t('settings.importDone', r))
    Object.assign(s, await api.get('/settings'))
  } catch (e) { toast.error(e.message) } finally { importing.value = false }
}
</script>

<template>
  <h1 class="page-title mb-4">{{ t('settings.title') }}</h1>
  <div v-if="loading" class="max-w-3xl space-y-4"><div v-for="i in 3" :key="i" class="skeleton h-40" /></div>
  <div v-else class="stagger max-w-3xl space-y-4">
    <UpdatePanel />
    <section class="card space-y-4 p-5" aria-labelledby="look-h">
      <h2 id="look-h" class="section-title">{{ t('theme.appearance') }}</h2>
      <div>
        <p class="label">{{ t('theme.mode') }}</p>
        <div class="inline-flex rounded-lg bg-surface-2 p-1" role="radiogroup" :aria-label="t('theme.mode')">
          <button v-for="m in ['system', 'light', 'dark']" :key="m" type="button" role="radio" :aria-checked="themeMode === m"
            class="h-8 rounded-md px-3 text-[13px] font-medium transition-colors" :class="themeMode === m ? 'bg-surface text-fg shadow-sm' : 'text-muted hover:text-fg'"
            @click="setTheme(m, $event)">{{ t('theme.' + m) }}</button>
        </div>
      </div>
      <div>
        <p class="label">{{ t('theme.palette') }}</p>
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-3" role="radiogroup" :aria-label="t('theme.palette')">
          <button v-for="p in palettes" :key="p.id" type="button" role="radio" :aria-checked="palette === p.id"
            class="flex h-11 items-center gap-2.5 rounded-lg border px-3 text-sm font-medium transition-all active:scale-[0.97]"
            :class="palette === p.id ? 'border-accent bg-accent-soft text-accent-text' : 'border-line hover:border-line-strong'"
            @click="setPalette(p.id, $event)">
            <span class="relative size-5 shrink-0 overflow-hidden rounded-full ring-1 ring-black/10" aria-hidden="true">
              <span class="absolute inset-0" :style="{ background: p.swatch[0] }" />
              <span class="absolute inset-y-0 right-0 w-1/2" :style="{ background: p.swatch[1] }" />
            </span>
            {{ t('theme.' + p.id) }}
          </button>
        </div>
        <p class="hint">{{ t('theme.paletteHint') }}</p>
      </div>
    </section>
    <form class="card" novalidate @submit.prevent="saveSettings">
      <div class="space-y-4 p-5">
        <h2 class="section-title">{{ t('settings.site') }}</h2>
        <div>
          <label class="label" for="st-name">{{ t('settings.siteName') }}</label>
          <input id="st-name" v-model="s.site_name" class="input max-w-sm" maxlength="64" :aria-invalid="!!errors.site_name" />
          <p v-if="errors.site_name" class="field-error">{{ errors.site_name }}</p>
        </div>
        <div>
          <label class="label" for="st-url">{{ t('settings.baseUrl') }}</label>
          <input id="st-url" v-model="s.public_base_url" class="input mono" type="url" placeholder="https://sub.example.com" spellcheck="false" :aria-invalid="!!errors.public_base_url" aria-describedby="st-url-hint" />
          <p v-if="errors.public_base_url" class="field-error">{{ errors.public_base_url }}</p>
          <p id="st-url-hint" class="hint">{{ t('settings.baseUrlHint') }} {{ s.env_base_url ? t('settings.baseUrlEnv', { v: s.env_base_url }) : t('settings.baseUrlEnvNone') }}</p>
        </div>
        <h2 class="section-title pt-2">{{ t('settings.subscription') }}</h2>
        <div class="grid gap-4 sm:grid-cols-3">
          <div>
            <label class="label" for="st-upd">{{ t('settings.updateInterval') }}</label>
            <input id="st-upd" v-model="s.update_interval_hours" type="number" min="1" max="168" class="input tabular-nums" :aria-invalid="!!errors.update_interval_hours" />
            <p v-if="errors.update_interval_hours" class="field-error">{{ errors.update_interval_hours }}</p>
            <p v-else class="hint">{{ t('settings.updateIntervalHint') }}</p>
          </div>
          <div>
            <label class="label" for="st-log">{{ t('settings.logRetention') }}</label>
            <input id="st-log" v-model="s.log_retention" type="number" min="100" max="100000" class="input tabular-nums" :aria-invalid="!!errors.log_retention" />
            <p v-if="errors.log_retention" class="field-error">{{ errors.log_retention }}</p>
            <p v-else class="hint">{{ t('settings.logRetentionHint') }}</p>
          </div>
          <div>
            <label class="label" for="st-sync">{{ t('settings.syncInterval') }}</label>
            <input id="st-sync" v-model="s.sync_interval_minutes" type="number" min="0" max="10080" class="input tabular-nums" :aria-invalid="!!errors.sync_interval_minutes" />
            <p v-if="errors.sync_interval_minutes" class="field-error">{{ errors.sync_interval_minutes }}</p>
            <p v-else class="hint">{{ t('settings.syncIntervalHint') }}</p>
          </div>
        </div>
      </div>
      <div class="flex justify-end border-t border-line px-5 py-3">
        <button type="submit" class="btn btn-primary" :disabled="saving"><Loader2 v-if="saving" class="size-4 animate-spin" aria-hidden="true" />{{ t('common.save') }}</button>
      </div>
    </form>

    <form class="card" novalidate @submit.prevent="changePassword">
      <div class="space-y-4 p-5">
        <div>
          <h2 class="section-title">{{ t('settings.changePassword') }}</h2>
          <p class="hint">{{ t('settings.passwordHint') }}</p>
        </div>
        <input type="text" autocomplete="username" :value="session.username" class="hidden" aria-hidden="true" tabindex="-1" />
        <div class="grid gap-4 sm:grid-cols-3">
          <div>
            <label class="label" for="pw-old">{{ t('settings.oldPassword') }}</label>
            <input id="pw-old" v-model="pw.old" type="password" autocomplete="current-password" class="input" :aria-invalid="!!pwErrors.old" />
            <p v-if="pwErrors.old" class="field-error">{{ pwErrors.old }}</p>
          </div>
          <div>
            <label class="label" for="pw-new">{{ t('settings.newPassword') }}</label>
            <input id="pw-new" v-model="pw.next" type="password" autocomplete="new-password" class="input" :aria-invalid="!!pwErrors.next" />
            <p v-if="pwErrors.next" class="field-error">{{ pwErrors.next }}</p>
          </div>
          <div>
            <label class="label" for="pw-confirm">{{ t('settings.confirmPassword') }}</label>
            <input id="pw-confirm" v-model="pw.confirm" type="password" autocomplete="new-password" class="input" :aria-invalid="!!pwErrors.confirm" />
            <p v-if="pwErrors.confirm" class="field-error">{{ pwErrors.confirm }}</p>
          </div>
        </div>
      </div>
      <div class="flex justify-end border-t border-line px-5 py-3">
        <button type="submit" class="btn btn-primary" :disabled="pwBusy"><Loader2 v-if="pwBusy" class="size-4 animate-spin" aria-hidden="true" />{{ t('settings.changePassword') }}</button>
      </div>
    </form>

    <section class="card space-y-4 p-5" aria-labelledby="data-h">
      <h2 id="data-h" class="section-title">{{ t('settings.data') }}</h2>
      <div class="flex flex-wrap items-start justify-between gap-3">
        <p class="min-w-0 flex-[1_1_16rem] text-sm text-muted">{{ t('settings.exportHint') }}</p>
        <button type="button" class="btn" @click="doExport"><Download class="size-4" aria-hidden="true" />{{ t('settings.export') }}</button>
      </div>
      <div class="flex flex-wrap items-start justify-between gap-3 border-t border-line pt-4">
        <p class="min-w-0 flex-[1_1_16rem] text-sm text-muted">{{ t('settings.importHint') }}</p>
        <button type="button" class="btn" :disabled="importing" @click="fileInput.click()"><Loader2 v-if="importing" class="size-4 animate-spin" aria-hidden="true" /><Upload v-else class="size-4" aria-hidden="true" />{{ t('settings.import') }}</button>
        <input ref="fileInput" type="file" accept="application/json,.json" class="hidden" :aria-label="t('settings.chooseFile')" @change="onFile" />
      </div>
    </section>
  </div>
</template>
