<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Plus, Upload, CloudDownload, Search, Pencil, Trash2, Gauge, ArrowUp, ArrowDown, Loader2, X, Cloud, Eye, EyeOff } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { typeLabels, nodeAddress, maskIn } from '../composables/format'
import Switch from '../components/Switch.vue'
import EmptyState from '../components/EmptyState.vue'
import NodeImportDialog from '../components/NodeImportDialog.vue'
import NodeEditDialog from '../components/NodeEditDialog.vue'
import SourcesDialog from '../components/SourcesDialog.vue'
import { warmEditor } from '../components/cmLoader'

const nodes = ref([])
const tags = ref({})
const loading = ref(true)
const q = ref('')
const group = ref('')
const status = ref('')
const selected = ref(new Set())
const latency = ref({})
const testing = ref(false)
const limit = ref(200)
const importOpen = ref(false)
const sourcesOpen = ref(false)
const editing = ref(null) // node object or {} for new
const editOpen = ref(false)
// Server addresses are partially hidden by default; the choice is kept per browser.
const MASK_KEY = 'clash-sub.maskServer'
const masked = ref(localStorage.getItem(MASK_KEY) !== '0')
function toggleMask() {
  masked.value = !masked.value
  try { localStorage.setItem(MASK_KEY, masked.value ? '1' : '0') } catch { /* private mode */ }
}

async function load() {
  try {
    const data = await api.get('/nodes')
    nodes.value = data.items
    tags.value = data.tags
    const ids = new Set(data.items.map((n) => n.id))
    selected.value = new Set([...selected.value].filter((id) => ids.has(id)))
  } catch (e) {
    toast.error(e.message)
  } finally {
    loading.value = false
  }
}
{ const c = peek('/nodes'); if (c) { nodes.value = c.items; tags.value = c.tags; loading.value = false } }
onMounted(() => {
  load()
  // Warm the remote-subscription list so that dialog opens with data already there.
  const idle = window.requestIdleCallback || ((cb) => setTimeout(cb, 600))
  idle(() => { api.get('/sources').catch(() => {}) }, { timeout: 2500 })
  warmEditor() // for the node edit dialog's YAML editor
})

// Paint the first screenful straight away and the rest one frame later, so
// opening the page (and its slide-in) is not held up by hundreds of rows.
const FIRST = 30
const renderCap = ref(FIRST)
let capTimer = 0
capTimer = setTimeout(() => { renderCap.value = Infinity }, 260) // after the page slide-in (220ms)
onBeforeUnmount(() => clearTimeout(capTimer))

const filtered = computed(() => {
  const s = q.value.trim().toLowerCase()
  return nodes.value.filter((n) => {
    if (status.value === 'enabled' && !n.enabled) return false
    if (status.value === 'disabled' && n.enabled) return false
    if (group.value && !n.tags.some((x) => x.toLowerCase() === group.value.toLowerCase())) return false
    if (s && !(n.name.toLowerCase().includes(s) || n.server.toLowerCase().includes(s) || n.type.includes(s) || (typeLabels[n.type] || '').toLowerCase().includes(s))) return false
    return true
  })
})
watch([q, group, status], () => { limit.value = 200 })
const visible = computed(() => filtered.value.slice(0, Math.min(limit.value, renderCap.value)))
const filtering = computed(() => !!(q.value || group.value || status.value))
const tagList = computed(() => Object.keys(tags.value).sort())

const allChecked = computed(() => filtered.value.length > 0 && filtered.value.every((n) => selected.value.has(n.id)))
const someChecked = computed(() => !allChecked.value && filtered.value.some((n) => selected.value.has(n.id)))
function toggleAll() {
  const s = new Set(selected.value)
  if (allChecked.value) filtered.value.forEach((n) => s.delete(n.id))
  else filtered.value.forEach((n) => s.add(n.id))
  selected.value = s
}
function toggle(id) {
  const s = new Set(selected.value)
  s.has(id) ? s.delete(id) : s.add(id)
  selected.value = s
}

async function batch(action) {
  const ids = [...selected.value]
  if (action === 'delete') {
    const ok = await confirm({ title: t('nodes.batchDeleteTitle'), message: t('nodes.batchDeleteConfirm', { n: ids.length }), okText: t('common.delete'), danger: true })
    if (!ok) return
  }
  try {
    const r = await api.post('/nodes/batch', { ids, action })
    toast.success(t('nodes.batchDone', { n: r.affected }))
    if (action === 'delete') selected.value = new Set()
    await load()
  } catch (e) {
    toast.error(e.message)
  }
}

async function setEnabled(n, v) {
  const prev = n.enabled
  n.enabled = v
  try {
    await api.patch(`/nodes/${n.id}`, { enabled: v })
  } catch (e) {
    n.enabled = prev
    toast.error(e.message)
  }
}

async function remove(n) {
  const ok = await confirm({ title: t('nodes.deleteTitle'), message: t('nodes.deleteConfirm', { name: n.name }), okText: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.del(`/nodes/${n.id}`)
    toast.success(t('common.deleted'))
    await load()
  } catch (e) {
    toast.error(e.message)
  }
}

async function move(n, dir) {
  const list = nodes.value
  const i = list.findIndex((x) => x.id === n.id)
  const j = i + dir
  if (i < 0 || j < 0 || j >= list.length) return
  const ids = list.map((x) => x.id)
  ;[ids[i], ids[j]] = [ids[j], ids[i]]
  const copy = [...list]
  ;[copy[i], copy[j]] = [copy[j], copy[i]]
  nodes.value = copy
  try {
    await api.post('/nodes/reorder', { ids })
  } catch (e) {
    toast.error(e.message)
    await load()
  }
}

async function runTest(ids) {
  if (!ids.length) return
  testing.value = true
  try {
    for (let i = 0; i < ids.length; i += 32) {
      const r = await api.post('/nodes/test', { ids: ids.slice(i, i + 32) })
      const m = { ...latency.value }
      for (const x of r.results) m[x.id] = x
      latency.value = m
    }
  } catch (e) {
    toast.error(e.message)
  } finally {
    testing.value = false
  }
}
const testTargets = () => (selected.value.size ? [...selected.value] : filtered.value.map((n) => n.id).slice(0, 500))

// One pass over the results instead of several look-ups per row on every render.
const latencyMap = computed(() => {
  const m = {}
  const ids = Object.keys(latency.value)
  if (!ids.length) return m
  const byId = masked.value ? new Map(nodes.value.map((n) => [n.id, n])) : null
  for (const k of ids) {
    const v = latencyViewRaw(k)
    if (v && v.tip && byId) { const n = byId.get(Number(k)) || byId.get(k); if (n) v.tip = maskIn(v.tip, n.server) }
    m[k] = v
  }
  return m
})
const latencyView = (id) => latencyMap.value[id] || null
function latencyViewRaw(id) {
  const l = latency.value[id]
  if (!l) return null
  if (l.error === 'udp') return { text: t('nodes.latencyUdp'), cls: 'text-subtle', tip: t('nodes.latencyUdpTip') }
  if (l.error === 'na') return { text: t('nodes.latencyNa'), cls: 'text-subtle', tip: l.detail || t('nodes.latencyNaTip') }
  if (l.error === 'timeout') return { text: t('nodes.latencyFail'), cls: 'text-bad', tip: t('nodes.latencyTimeoutTip') }
  if (l.error === 'invalid') return { text: t('nodes.latencyInvalid'), cls: 'text-bad', tip: l.detail || '' }
  if (l.error) return { text: t('nodes.latencyUnreachable'), cls: 'text-bad', tip: l.detail || '' }
  return { text: l.ms + ' ms', cls: l.ms < 200 ? 'text-ok' : l.ms < 500 ? 'text-warn' : 'text-bad' }
}

function openEdit(n) {
  editing.value = n ? { ...n } : null
  editOpen.value = true
}
function clearFilters() { q.value = ''; group.value = ''; status.value = '' }
</script>

<template>
  <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
    <h1 class="page-title">{{ t('nodes.title') }} <span v-if="!loading" class="ml-1 text-sm font-normal text-muted tabular-nums">{{ nodes.length }}</span></h1>
    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="btn" @click="sourcesOpen = true"><CloudDownload class="size-4" aria-hidden="true" /><span class="max-sm:sr-only">{{ t('nodes.sources') }}</span></button>
      <button type="button" class="btn" @click="openEdit(null)"><Plus class="size-4" aria-hidden="true" /><span class="max-sm:sr-only">{{ t('nodes.add') }}</span></button>
      <button type="button" class="btn btn-primary" @click="importOpen = true"><Upload class="size-4" aria-hidden="true" />{{ t('nodes.import') }}</button>
    </div>
  </div>

  <!-- Toolbar -->
  <div class="mb-3 flex flex-wrap items-center gap-2">
    <div class="relative min-w-0 flex-[1_1_14rem]">
      <Search class="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-subtle" aria-hidden="true" />
      <input v-model="q" type="search" class="input pl-8" :placeholder="t('nodes.searchPlaceholder')" :aria-label="t('common.search')" />
    </div>
    <select v-model="group" class="input w-auto min-w-0 flex-[0_1_10rem]" :aria-label="t('common.tags')">
      <option value="">{{ t('nodes.allGroups') }}</option>
      <option v-for="g in tagList" :key="g" :value="g">{{ g }} ({{ tags[g] }})</option>
    </select>
    <select v-model="status" class="input w-auto min-w-0 flex-[0_1_8rem]" :aria-label="t('common.status')">
      <option value="">{{ t('nodes.allStatus') }}</option>
      <option value="enabled">{{ t('common.enabled') }}</option>
      <option value="disabled">{{ t('common.disabled') }}</option>
    </select>
    <button type="button" class="btn" :data-tip="masked ? t('nodes.showServer') : t('nodes.hideServer')" :aria-label="masked ? t('nodes.showServer') : t('nodes.hideServer')" :aria-pressed="!masked" @click="toggleMask">
      <EyeOff v-if="masked" class="size-4" aria-hidden="true" /><Eye v-else class="size-4" aria-hidden="true" />
      <span class="max-sm:sr-only">{{ masked ? t('nodes.serverHidden') : t('nodes.serverShown') }}</span>
    </button>
    <button type="button" class="btn" :disabled="testing || !filtered.length" @click="runTest(testTargets())">
      <Loader2 v-if="testing" class="size-4 animate-spin" aria-hidden="true" /><Gauge v-else class="size-4" aria-hidden="true" />
      <span class="max-sm:sr-only">{{ testing ? t('nodes.testing') : t('nodes.test') }}</span>
    </button>
  </div>

  <!-- Batch bar -->
  <Transition enter-active-class="transition duration-150" enter-from-class="opacity-0 -translate-y-1" leave-active-class="transition duration-100" leave-to-class="opacity-0">
    <div v-if="selected.size" class="sticky top-14 z-20 mb-3 flex flex-wrap items-center gap-2 rounded-xl border border-accent/30 bg-accent-soft px-3 py-2 md:top-2" role="region" :aria-label="t('common.selected', { n: selected.size })">
      <span class="mr-auto text-sm font-medium text-accent-text">{{ t('common.selected', { n: selected.size }) }}</span>
      <button type="button" class="btn btn-sm" @click="batch('enable')">{{ t('nodes.batchEnable') }}</button>
      <button type="button" class="btn btn-sm" @click="batch('disable')">{{ t('nodes.batchDisable') }}</button>
      <button type="button" class="btn btn-sm text-bad" @click="batch('delete')"><Trash2 class="size-3.5" aria-hidden="true" />{{ t('nodes.batchDelete') }}</button>
      <button type="button" class="icon-btn" :aria-label="t('common.clearSelection')" @click="selected = new Set()"><X class="size-4" /></button>
    </div>
  </Transition>

  <div class="card overflow-hidden">
    <!-- Skeleton -->
    <div v-if="loading" class="divide-y divide-line">
      <div v-for="i in 8" :key="i" class="flex items-center gap-3 px-4 py-3"><div class="skeleton size-4" /><div class="skeleton h-4 flex-1" /><div class="skeleton h-4 w-16" /><div class="skeleton hidden h-4 w-40 sm:block" /></div>
    </div>

    <EmptyState v-else-if="!nodes.length" :title="t('nodes.empty')" :hint="t('nodes.emptyHint')">
      <button type="button" class="btn btn-primary" @click="importOpen = true"><Upload class="size-4" aria-hidden="true" />{{ t('nodes.import') }}</button>
      <button type="button" class="btn" @click="sourcesOpen = true"><CloudDownload class="size-4" aria-hidden="true" />{{ t('nodes.sources') }}</button>
    </EmptyState>
    <EmptyState v-else-if="!filtered.length" variant="search" :title="t('nodes.noMatch')" :hint="t('nodes.noMatchHint')">
      <button type="button" class="btn" @click="clearFilters">{{ t('common.clearSelection') }}</button>
    </EmptyState>

    <template v-else>
      <!-- Header -->
      <div class="grid grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-3 border-b border-line bg-surface-2/60 px-4 py-2 text-xs font-medium text-muted md:grid-cols-[1.25rem_minmax(0,1.6fr)_6.5rem_minmax(0,1.3fr)_4.5rem_3rem_7.5rem]">
        <input type="checkbox" class="checkbox" :checked="allChecked" :indeterminate="someChecked" :aria-label="t('common.selectAll')" @change="toggleAll" />
        <span>{{ t('nodes.colName') }}</span>
        <span class="hidden md:block">{{ t('nodes.colType') }}</span>
        <span class="hidden md:block">{{ t('nodes.colServer') }}</span>
        <span class="hidden md:block">{{ t('nodes.colLatency') }}</span>
        <span class="hidden md:block">{{ t('nodes.colEnabled') }}</span>
        <span class="text-right">{{ t('common.actions') }}</span>
      </div>
      <ul class="stagger divide-y divide-line">
        <li v-for="n in visible" :key="n.id" class="node-row grid grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 px-4 py-2.5 transition-colors hover:bg-hover/60 md:grid-cols-[1.25rem_minmax(0,1.6fr)_6.5rem_minmax(0,1.3fr)_4.5rem_3rem_7.5rem]" :class="{ 'bg-accent-soft/40': selected.has(n.id) }">
          <input type="checkbox" class="checkbox" :checked="selected.has(n.id)" :aria-label="n.name" @change="toggle(n.id)" />
          <div class="min-w-0">
            <div class="flex min-w-0 items-center gap-1.5">
              <span class="truncate text-sm font-medium" :class="n.enabled ? '' : 'text-muted line-through decoration-1'" :title="n.name">{{ n.name }}</span>
              <Cloud v-if="n.source_id" class="size-3.5 shrink-0 text-subtle" :aria-label="t('nodes.fromSource')" />
            </div>
            <div class="mt-0.5 flex min-w-0 flex-wrap items-center gap-1">
              <span class="badge md:hidden">{{ typeLabels[n.type] || n.type }}</span>
              <span v-for="tg in n.tags" :key="tg" class="badge">{{ tg }}</span>
              <span class="mono truncate text-xs text-muted md:hidden">{{ nodeAddress(n, masked) }}</span>
              <span v-if="latencyView(n.id)" class="text-xs tabular-nums md:hidden" :class="latencyView(n.id).cls">{{ latencyView(n.id).text }}</span>
            </div>
          </div>
          <span class="hidden min-w-0 md:block"><span class="badge max-w-full truncate" :title="typeLabels[n.type] || n.type">{{ typeLabels[n.type] || n.type }}</span></span>
          <span class="mono hidden truncate text-[13px] text-muted md:block" :title="nodeAddress(n, masked)">{{ nodeAddress(n, masked) }}</span>
          <span class="hidden text-[13px] tabular-nums md:block" :class="latencyView(n.id)?.cls" :title="latencyView(n.id)?.tip">{{ latencyView(n.id)?.text || '—' }}</span>
          <span class="hidden md:block"><Switch :model-value="n.enabled" size="sm" :label="t('nodes.colEnabled') + ' ' + n.name" @update:model-value="(v) => setEnabled(n, v)" /></span>
          <div class="flex items-center justify-end gap-0.5">
            <span class="mr-1 md:hidden"><Switch :model-value="n.enabled" size="sm" :label="t('nodes.colEnabled') + ' ' + n.name" @update:model-value="(v) => setEnabled(n, v)" /></span>
            <template v-if="!filtering">
              <button type="button" class="icon-btn hidden lg:inline-flex" :data-tip="t('common.moveUp')" :aria-label="t('common.moveUp')" @click="move(n, -1)"><ArrowUp class="size-4" /></button>
              <button type="button" class="icon-btn hidden lg:inline-flex" :data-tip="t('common.moveDown')" :aria-label="t('common.moveDown')" @click="move(n, 1)"><ArrowDown class="size-4" /></button>
            </template>
            <button type="button" class="icon-btn" :data-tip="t('common.edit')" :aria-label="t('common.edit') + ' ' + n.name" @click="openEdit(n)"><Pencil class="size-4" /></button>
            <button type="button" class="icon-btn danger tip-end" :data-tip="t('common.delete')" :aria-label="t('common.delete') + ' ' + n.name" @click="remove(n)"><Trash2 class="size-4" /></button>
          </div>
        </li>
      </ul>
      <div v-if="filtered.length > limit" class="border-t border-line p-3 text-center">
        <button type="button" class="btn btn-sm" @click="limit += 500">{{ t('common.loadMore', { n: filtered.length - limit }) }}</button>
      </div>
    </template>
  </div>

  <NodeImportDialog :open="importOpen" :tags="tagList" @close="importOpen = false" @imported="load" />
  <NodeEditDialog :open="editOpen" :node="editing" :tags="tagList" @close="editOpen = false" @saved="load" />
  <SourcesDialog :open="sourcesOpen" :tags="tagList" @close="sourcesOpen = false" @changed="load" />
</template>
