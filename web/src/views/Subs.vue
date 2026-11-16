<script setup>
import { computed, onMounted, ref } from 'vue'
import { Plus, Search, Copy, QrCode, Pencil, RotateCcw, Trash2, Eye, CalendarClock, Activity, Layers, ExternalLink, Info, TriangleAlert } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { copyText, fmtBytes, fmtDate, fmtRelative } from '../composables/format'
import EmptyState from '../components/EmptyState.vue'
import SubEditDialog from '../components/SubEditDialog.vue'
import SubShareDialog from '../components/SubShareDialog.vue'
import PreviewDialog from '../components/PreviewDialog.vue'
import { subLinks } from '../composables/subLinks'

const subs = ref([])
const nodes = ref([])
const tags = ref({})
const loading = ref(true)
const q = ref('')
const editOpen = ref(false)
const editing = ref(null)
const shareSub = ref(null)
const previewSub = ref(null)

async function load() {
  try {
    const [s, n] = await Promise.all([api.get('/subs'), api.get('/nodes')])
    subs.value = s.items
    nodes.value = n.items
    tags.value = n.tags
  } catch (e) {
    toast.error(e.message)
  } finally {
    loading.value = false
  }
}
{ const s = peek('/subs'), n = peek('/nodes'); if (s && n) { subs.value = s.items; nodes.value = n.items; tags.value = n.tags; loading.value = false } }
onMounted(load)

const filtered = computed(() => {
  const s = q.value.trim().toLowerCase()
  if (!s) return subs.value
  return subs.value.filter((x) => x.name.toLowerCase().includes(s) || (x.note || '').toLowerCase().includes(s))
})

function status(s) {
  if (!s.enabled) return { text: t('subs.statusDisabled'), cls: '' }
  if (s.expired) return { text: t('subs.statusExpired'), cls: 'badge-bad' }
  if (s.expire_at && new Date(s.expire_at) - Date.now() < 7 * 86400e3) return { text: t('subs.statusExpiring'), cls: 'badge-warn' }
  return { text: t('subs.statusActive'), cls: 'badge-ok' }
}
function scopeText(s) {
  if (s.node_scope === 'groups') return t('subs.scopeSummaryGroups', { v: s.scope_tags.join('、') })
  if (s.node_scope === 'manual') return t('subs.scopeManual')
  return t('subs.scopeAll')
}
const pct = (s) => (s.traffic_total > 0 ? Math.min(100, (s.traffic_used / s.traffic_total) * 100) : 0)

function openEdit(s) {
  editing.value = s
  editOpen.value = true
}

async function copyLink(s) {
  const l = subLinks(s).url
  if (!l) { toast.error(t('subs.noBaseUrl')); return }
  await copyText(l)
}
function openShare(s) {
  shareSub.value = s
}

async function reset(s) {
  const ok = await confirm({ title: t('subs.resetTitle'), message: t('subs.resetConfirm', { name: s.name }), okText: t('subs.resetToken'), danger: true })
  if (!ok) return
  try {
    const v = await api.post(`/subs/${s.id}/reset-token`)
    Object.assign(s, v)
    toast.success(t('subs.resetDone'))
  } catch (e) { toast.error(e.message) }
}

async function remove(s) {
  const ok = await confirm({ title: t('subs.deleteTitle'), message: t('subs.deleteConfirm', { name: s.name }), okText: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.del(`/subs/${s.id}`)
    toast.success(t('common.deleted'))
    await load()
  } catch (e) { toast.error(e.message) }
}
</script>

<template>
  <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
    <h1 class="page-title">{{ t('subs.title') }} <span v-if="!loading" class="ml-1 text-sm font-normal text-muted tabular-nums">{{ subs.length }}</span></h1>
    <button type="button" class="btn btn-primary" @click="openEdit(null)"><Plus class="size-4" aria-hidden="true" />{{ t('subs.create') }}</button>
  </div>

  <div v-if="subs.length > 3" class="relative mb-3 max-w-md">
    <Search class="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-subtle" aria-hidden="true" />
    <input v-model="q" type="search" class="input pl-8" :placeholder="t('subs.searchPlaceholder')" :aria-label="t('common.search')" />
  </div>

  <div v-if="loading" class="grid gap-3 sm:grid-cols-2 md:grid-cols-1 lg:grid-cols-2 xl:grid-cols-3">
    <div v-for="i in 3" :key="i" class="card space-y-3 p-4"><div class="skeleton h-5 w-32" /><div class="skeleton h-3 w-48" /><div class="skeleton h-2 w-full" /><div class="skeleton h-8 w-full" /></div>
  </div>
  <div v-else-if="!subs.length" class="card">
    <EmptyState :title="t('subs.empty')" :hint="t('subs.emptyHint')">
      <button type="button" class="btn btn-primary" @click="openEdit(null)"><Plus class="size-4" aria-hidden="true" />{{ t('subs.create') }}</button>
    </EmptyState>
  </div>
  <div v-else-if="!filtered.length" class="card"><EmptyState variant="search" :title="t('subs.noMatch')" /></div>

  <ul v-else class="stagger grid gap-3 sm:grid-cols-2 md:grid-cols-1 lg:grid-cols-2 xl:grid-cols-3 3xl:grid-cols-4">
    <li v-for="s in filtered" :key="s.id" class="card card-lift flex min-w-0 flex-col gap-4 p-4">
      <div class="flex items-start justify-between gap-2">
        <div class="min-w-0">
          <h2 class="truncate text-[15px] font-semibold" :title="s.name">{{ s.name }}</h2>
          <p v-if="s.note" class="mt-0.5 line-clamp-2 break-words text-xs text-muted">{{ s.note }}</p>
        </div>
        <span class="badge shrink-0" :class="status(s).cls">{{ status(s).text }}</span>
      </div>

      <dl class="-mt-1 space-y-1.5 text-[13px]">
        <div class="flex items-center gap-2" :class="s.node_count === 0 ? 'text-bad' : 'text-muted'"><TriangleAlert v-if="s.node_count === 0" class="size-3.5 shrink-0" aria-hidden="true" /><Layers v-else class="size-3.5 shrink-0" aria-hidden="true" /><dt class="sr-only">{{ t('subs.scope') }}</dt><dd class="truncate">{{ scopeText(s) }}<template v-if="s.node_count >= 0"> · {{ s.node_count === 0 ? t('subs.noNodes') : t('subs.nodeCount', { n: s.node_count }) }}</template></dd></div>
        <div class="flex items-center gap-2 text-muted"><CalendarClock class="size-3.5 shrink-0" aria-hidden="true" /><dt class="sr-only">{{ t('subs.expire') }}</dt><dd class="truncate tabular-nums">{{ s.expire_at ? fmtDate(s.expire_at) : t('subs.expireNever') }}</dd></div>
        <div class="flex items-center gap-2 text-muted"><Activity class="size-3.5 shrink-0" aria-hidden="true" /><dt class="sr-only">{{ t('subs.lastAccess') }}</dt><dd class="truncate">{{ t('subs.lastAccess') }}：{{ s.last_access ? fmtRelative(s.last_access) : t('subs.neverAccessed') }}</dd></div>
      </dl>

      <div v-if="s.traffic_total > 0">
        <div class="mb-1 flex justify-between text-xs text-muted tabular-nums"><span>{{ t('subs.traffic') }}</span><span>{{ t('subs.trafficOf', { used: fmtBytes(s.traffic_used), total: fmtBytes(s.traffic_total) }) }}</span></div>
        <div class="h-1.5 overflow-hidden rounded-full bg-surface-2" role="progressbar" :aria-valuenow="Math.round(pct(s))" aria-valuemin="0" aria-valuemax="100" :aria-label="t('subs.traffic')">
          <div class="h-full rounded-full" :class="pct(s) > 90 ? 'bg-bad' : pct(s) > 70 ? 'bg-warn' : 'bg-accent'" :style="{ width: pct(s) + '%' }" style="transition: width .7s cubic-bezier(.2,.7,.2,1)" />
        </div>
      </div>

      <div v-if="!s.url" class="flex items-start gap-2 rounded-lg bg-warn-soft px-3 py-2 text-[13px] text-warn">
        <TriangleAlert class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" /><span>{{ t('subs.noBaseUrl') }}</span>
      </div>
      <div v-else class="min-w-0 rounded-lg border border-line px-2.5 py-1.5">
        <div class="flex items-center gap-0.5">
          <span class="mr-auto truncate text-[13px] font-medium">{{ t('subs.linkAuto') }}</span>
          <a :href="subLinks(s).clashDeep" class="icon-btn" :data-tip="t('subs.importClash')" :aria-label="t('subs.importClash') + ' ' + s.name"><ExternalLink class="size-4" aria-hidden="true" /></a>
          <button type="button" class="icon-btn" :data-tip="t('subs.copyLink')" :aria-label="t('subs.copyLink') + ' ' + s.name" @click="copyLink(s)"><Copy class="size-4" aria-hidden="true" /></button>
          <button type="button" class="icon-btn tip-end" :data-tip="t('subs.qr')" :aria-label="t('subs.qr') + ' ' + s.name" @click="openShare(s)"><QrCode class="size-4" aria-hidden="true" /></button>
        </div>
        <p class="mono truncate text-[11.5px] text-muted" :title="subLinks(s).url">{{ subLinks(s).url }}</p>
        <p class="mt-0.5 flex items-start gap-1 text-[11.5px] text-subtle" :title="t('subs.autoHint')">
          <Info class="mt-px size-3 shrink-0" aria-hidden="true" /><span>{{ t('subs.autoHintShort') }}</span>
        </p>
      </div>

      <div class="mt-auto flex flex-wrap items-center justify-end gap-1 border-t border-line pt-3">
        <button type="button" class="icon-btn" :data-tip="t('subs.preview')" :aria-label="t('subs.preview') + ' ' + s.name" @click="previewSub = s"><Eye class="size-4" /></button>
        <button type="button" class="icon-btn" :data-tip="t('common.edit')" :aria-label="t('common.edit') + ' ' + s.name" @click="openEdit(s)"><Pencil class="size-4" /></button>
        <button type="button" class="icon-btn danger" :data-tip="t('subs.resetToken')" :aria-label="t('subs.resetToken') + ' ' + s.name" @click="reset(s)"><RotateCcw class="size-4" /></button>
        <button type="button" class="icon-btn danger tip-end" :data-tip="t('common.delete')" :aria-label="t('common.delete') + ' ' + s.name" @click="remove(s)"><Trash2 class="size-4" /></button>
      </div>
    </li>
  </ul>

  <SubEditDialog :open="editOpen" :sub="editing" :nodes="nodes" :tags="tags" @close="editOpen = false" @saved="load" />
  <SubShareDialog :sub="shareSub" @close="shareSub = null" />
  <PreviewDialog :sub="previewSub" @close="previewSub = null" />
</template>
