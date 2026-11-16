<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RefreshCw, ArrowUpCircle, Loader2, ExternalLink } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { session } from '../session'

const info = ref(peek('/update'))
const checking = ref(false)
const updating = ref(false)
const phase = ref('') // downloading | installing
let timer = null

async function load(check = false) {
  checking.value = check
  try {
    const r = await api.get('/update' + (check ? '?check=1' : ''))
    info.value = r
    session.updateAvailable = !!r.available && !r.check_error
    if (check && r.check_error) toast.error(r.check_error)
    else if (check && !r.available) toast.success(t('update.upToDate'))
  } catch (e) { if (check) toast.error(e.message) } finally { checking.value = false }
}

onMounted(() => load(false))
onBeforeUnmount(() => clearTimeout(timer))

const latest = computed(() => info.value?.latest)
const notes = computed(() => (latest.value?.notes || '').trim())

async function doUpdate() {
  const ok = await confirm({ title: t('update.confirmTitle'), message: t('update.confirmMsg', { from: info.value.current, to: latest.value.version }), okText: t('update.now') })
  if (!ok) return
  updating.value = true
  phase.value = 'downloading'
  const from = info.value.current
  try {
    info.value = await api.post('/update/apply', {})
  } catch (e) { toast.error(e.message); updating.value = false; return }
  const started = Date.now()
  const poll = async () => {
    if (Date.now() - started > 5 * 60 * 1000) { updating.value = false; toast.error(t('update.timeout')); return }
    try {
      const r = await api.get('/update')
      info.value = r
      if (r.stage_error) { updating.value = false; toast.error(r.stage_error); return }
      if (!r.staging) phase.value = 'installing'
      if (r.current !== from) { toast.success(t('update.done', { v: r.current })); setTimeout(() => location.reload(), 1200); return }
      if (r.last_result && !r.last_result.ok && !r.pending) { updating.value = false; toast.error(r.last_result.message); return }
    } catch { phase.value = 'installing' } // service restarting
    timer = setTimeout(poll, 2500)
  }
  timer = setTimeout(poll, 2000)
}

function fmtDate(s) { return s ? new Date(s).toLocaleString() : '' }
</script>

<template>
  <section class="card space-y-4 p-5" aria-labelledby="upd-h">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <h2 id="upd-h" class="section-title">{{ t('update.title') }}</h2>
        <p class="hint flex items-center gap-1.5">{{ t('update.current') }} <span class="mono">{{ session.version || info?.current }}</span><span v-if="session.updateAvailable" class="size-2 rounded-full bg-bad" :aria-label="t('update.badge')" /></p>
      </div>
      <button type="button" class="btn" :disabled="checking || updating" @click="load(true)">
        <Loader2 v-if="checking" class="size-4 animate-spin" aria-hidden="true" /><RefreshCw v-else class="size-4" aria-hidden="true" />{{ t('update.check') }}
      </button>
    </div>

    <template v-if="info">
      <div v-if="info.available && !info.check_error" class="space-y-3 rounded-lg border border-line p-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <p class="text-sm"><ArrowUpCircle class="mr-1 inline size-4 align-[-3px] text-accent-text" aria-hidden="true" />{{ t('update.available', { v: latest.version }) }}<span v-if="latest.published_at" class="text-muted"> · {{ fmtDate(latest.published_at) }}</span></p>
          <div class="flex gap-2">
            <a v-if="latest.url" :href="latest.url" target="_blank" rel="noopener noreferrer" class="btn"><ExternalLink class="size-4" aria-hidden="true" />{{ t('update.notes') }}</a>
            <button type="button" class="btn btn-primary" :disabled="updating || !info.updater_installed" @click="doUpdate">
              <Loader2 v-if="updating" class="size-4 animate-spin" aria-hidden="true" />{{ updating ? t('update.' + phase) : t('update.now') }}
            </button>
          </div>
        </div>
        <pre v-if="notes" class="max-h-48 overflow-auto whitespace-pre-wrap text-xs text-muted">{{ notes }}</pre>
        <p v-if="!info.updater_installed" class="hint">{{ t('update.notInstalled') }} <code class="mono">sudo /usr/local/bin/clash-sub -install-updater</code></p>
        <p v-else class="hint">{{ t('update.howItWorks') }}</p>
      </div>
      <p v-if="info.last_result && !updating" class="hint" :class="info.last_result.ok ? '' : 'text-bad'">{{ t('update.last') }}{{ info.last_result.message }}（{{ fmtDate(info.last_result.at) }}）</p>
    </template>
  </section>
</template>
