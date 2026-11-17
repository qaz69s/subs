<script setup>
import { reactive, ref, watch } from 'vue'
import { RefreshCw, Trash2, Plus, Loader2, CircleAlert } from 'lucide-vue-next'
import Modal from './Modal.vue'
import TagInput from './TagInput.vue'
import Switch from './Switch.vue'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { fmtRelative, fmtDate } from '../composables/format'

const props = defineProps({ open: Boolean, tags: { type: Array, default: () => [] } })
const emit = defineEmits(['close', 'changed'])
const items = ref([])
const loading = ref(false)
const syncing = ref({})
const adding = ref(false)
const form = reactive({ name: '', url: '', tags: [] })
const errors = reactive({})
const interval = ref(null) // null = not known yet

async function load() {
  loading.value = true
  try {
    const [src, st] = await Promise.all([api.get('/sources'), api.get('/settings')])
    items.value = src.items
    interval.value = st.sync_interval_minutes
  } catch (e) {
    toast.error(e.message)
  } finally {
    loading.value = false
  }
}
// Open with the last known list at once; refresh after the slide-in has finished.
let openTimer = 0
watch(() => props.open, (v) => {
  clearTimeout(openTimer)
  if (!v) return
  adding.value = false
  const c = peek('/sources')
  const st = peek('/settings')
  if (c) items.value = c.items
  if (st) interval.value = st.sync_interval_minutes
  // Always refresh after the sheet has finished sliding in, so nothing resizes mid-animation.
  openTimer = setTimeout(load, 300)
})

async function add() {
  Object.keys(errors).forEach((k) => delete errors[k])
  if (!form.name.trim()) errors.name = t('sources.nameRequired')
  if (!/^https?:\/\/\S+$/i.test(form.url.trim())) errors.url = t('sources.urlInvalid')
  if (Object.keys(errors).length) return
  try {
    const s = await api.post('/sources', { name: form.name.trim(), url: form.url.trim(), tags: form.tags })
    Object.assign(form, { name: '', url: '', tags: [] })
    adding.value = false
    await load()
    await sync(s)
  } catch (e) {
    errors.url = e.message
  }
}

async function sync(s) {
  syncing.value = { ...syncing.value, [s.id]: true }
  try {
    const r = await api.post(`/sources/${s.id}/sync`)
    let msg = t('sources.syncDone', { a: r.added, u: r.updated, r: r.removed })
    if (r.failed.length) msg += t('sources.syncFailedLines', { n: r.failed.length })
    toast.success(msg)
    emit('changed')
  } catch (e) {
    toast.error(e.message)
  } finally {
    syncing.value = { ...syncing.value, [s.id]: false }
    await load()
  }
}

async function toggle(s, v) {
  try {
    await api.patch(`/sources/${s.id}`, { enabled: v })
    s.enabled = v
  } catch (e) { toast.error(e.message) }
}

async function remove(s) {
  const ok = await confirm({ title: t('sources.deleteTitle'), message: t('sources.deleteConfirm', { name: s.name }), okText: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.del(`/sources/${s.id}`)
    toast.success(t('common.deleted'))
    emit('changed')
    await load()
  } catch (e) { toast.error(e.message) }
}

function shortUrl(u) {
  try {
    const x = new URL(u)
    return x.host + (x.pathname.length > 12 ? x.pathname.slice(0, 8) + '…' : x.pathname)
  } catch { return u }
}
</script>

<template>
  <Modal :open="open" :title="t('sources.title')" size="lg" @close="emit('close')">
    <p class="text-sm text-muted">{{ t('sources.hint') }}</p>
    <!-- Kept in place (invisible) until known, so the sheet's height never changes while it opens. -->
    <p class="mt-1 text-xs text-muted" :class="interval === null ? 'invisible' : ''">{{ t('sources.intervalHint', { n: interval ? interval + ' min' : t('sources.intervalOff') }) }}</p>

    <p v-if="!items.length && !adding" class="mt-6 text-center text-sm text-muted">{{ t('sources.empty') }}</p>
    <ul v-else class="mt-4 divide-y divide-line rounded-lg border border-line">
      <li v-for="s in items" :key="s.id" class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="truncate text-sm font-medium">{{ s.name }}</span>
            <span v-if="s.last_count" class="badge">{{ t('sources.count', { n: s.last_count }) }}</span>
          </div>
          <p class="mono truncate text-xs text-muted" :title="s.url">{{ shortUrl(s.url) }}</p>
          <p class="mt-0.5 flex items-center gap-1 text-xs" :class="s.last_error && !s.last_error.includes('条') ? 'text-bad' : 'text-muted'">
            <CircleAlert v-if="s.last_error" class="size-3 shrink-0" aria-hidden="true" />
            <span class="truncate" :title="s.last_sync_at ? fmtDate(s.last_sync_at) : ''">{{ t('sources.lastSync') }}：{{ s.last_sync_at ? fmtRelative(s.last_sync_at) : t('sources.neverSynced') }}<template v-if="s.last_error"> · {{ s.last_error }}</template></span>
          </p>
        </div>
        <div class="flex items-center gap-1">
          <Switch :model-value="s.enabled" size="sm" :label="t('common.enabled') + ' ' + s.name" @update:model-value="(v) => toggle(s, v)" />
          <button type="button" class="icon-btn" :data-tip="t('sources.sync')" :aria-label="t('sources.sync') + ' ' + s.name" :disabled="syncing[s.id]" @click="sync(s)">
            <RefreshCw class="size-4" :class="syncing[s.id] ? 'animate-spin' : ''" />
          </button>
          <button type="button" class="icon-btn danger tip-end" :data-tip="t('common.delete')" :aria-label="t('common.delete') + ' ' + s.name" @click="remove(s)"><Trash2 class="size-4" /></button>
        </div>
      </li>
    </ul>

    <form v-if="adding" class="mt-4 space-y-3 rounded-lg border border-line p-3" novalidate @submit.prevent="add">
      <div class="grid gap-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
        <div>
          <label class="label" for="src-name">{{ t('sources.name') }}</label>
          <input id="src-name" v-model="form.name" class="input" maxlength="64" autofocus :aria-invalid="!!errors.name" />
          <p v-if="errors.name" class="field-error">{{ errors.name }}</p>
        </div>
        <div class="min-w-0">
          <label class="label" for="src-url">{{ t('sources.url') }}</label>
          <input id="src-url" v-model="form.url" class="input mono text-[12.5px]" type="url" placeholder="https://" spellcheck="false" :aria-invalid="!!errors.url" />
          <p v-if="errors.url" class="field-error">{{ errors.url }}</p>
          <p v-else class="hint">{{ t('sources.urlHint') }}</p>
        </div>
      </div>
      <div>
        <label class="label" for="src-tags">{{ t('sources.tags') }}</label>
        <TagInput id="src-tags" v-model="form.tags" :suggestions="tags" />
      </div>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-sm" @click="adding = false">{{ t('common.cancel') }}</button>
        <button type="submit" class="btn btn-primary btn-sm">{{ t('common.add') }}</button>
      </div>
    </form>

    <template #footer>
      <button v-if="!adding" type="button" class="btn mr-auto" @click="adding = true"><Plus class="size-4" aria-hidden="true" />{{ t('sources.add') }}</button>
      <button type="button" class="btn btn-primary" @click="emit('close')">{{ t('common.close') }}</button>
    </template>
  </Modal>
</template>
