<script setup>
import { computed, onMounted, ref } from 'vue'
import { Server, Link2, Download, CalendarClock, TriangleAlert, ArrowRight } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { fmtDate, fmtRelative, maskServer } from '../composables/format'
import Modal from '../components/Modal.vue'
import EmptyState from '../components/EmptyState.vue'
import CountUp from '../components/CountUp.vue'

const stats = ref(null)
const loading = ref(true)
const logsOpen = ref(false)
const logs = ref([])
const logsLoading = ref(false)
// Rows rendered in the dialog: a first screenful while the sheet slides in,
// the rest once the animation is over, so opening never stutters.
const logsShown = ref(30)
const logsVisible = computed(() => logs.value.slice(0, logsShown.value))
const LOGS = '/logs?limit=200'

async function load() {
  try {
    stats.value = await api.get('/stats')
  } catch (e) {
    toast.error(e.message)
  } finally {
    loading.value = false
  }
}
{ const c = peek('/stats'); if (c) { stats.value = c; loading.value = false } }
onMounted(() => {
  load()
  // Warm the full log list in the background so 查看全部 opens instantly.
  const idle = window.requestIdleCallback || ((fn) => setTimeout(fn, 1200))
  idle(() => api.get(LOGS).catch(() => {}))
})

const maxHour = computed(() => Math.max(1, ...(stats.value?.hourly || []).map((h) => h.count)))
const cards = computed(() => {
  const s = stats.value
  if (!s) return []
  return [
    { label: t('dashboard.nodes'), value: s.nodes_total, sub: t('dashboard.nodesSub', { n: s.nodes_enabled }), icon: Server, to: '/nodes' },
    { label: t('dashboard.subs'), value: s.subs_total, sub: t('dashboard.subsSub', { n: s.subs_enabled }), icon: Link2, to: '/subs' },
    { label: t('dashboard.pulls'), value: s.pulls_24h, sub: t('dashboard.pullsSub'), icon: Download },
    { label: t('dashboard.expiring'), value: s.expiring.length, sub: t('dashboard.expiringSub'), icon: CalendarClock, warn: s.expiring.length > 0 },
  ]
})
const expired = (s) => new Date(s.expire_at) <= new Date()
const hourLabel = (h) => new Date(h).getHours().toString().padStart(2, '0') + ':00'

async function openLogs() {
  // Paint at once from what we already have (cached list, else the recent
  // rows on the dashboard), refresh in the background, and only grow the
  // list after the sheet animation has finished.
  const cached = peek(LOGS)
  logs.value = cached?.items || stats.value?.recent || []
  logsLoading.value = !logs.value.length
  logsShown.value = 30
  logsOpen.value = true
  const settled = new Promise((r) => setTimeout(r, 320))
  try {
    const fresh = (await api.get(LOGS)).items
    await settled
    logs.value = fresh
  } catch (e) {
    if (!logs.value.length) toast.error(e.message)
  } finally {
    logsLoading.value = false
  }
  await settled
  logsShown.value = Infinity
}
</script>

<template>
  <div class="mb-5 flex items-center justify-between gap-3">
    <h1 class="page-title">{{ t('dashboard.title') }}</h1>
  </div>

  <div v-if="stats && !stats.base_url_set" class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-warn/30 bg-warn-soft px-4 py-3 text-sm text-warn" role="alert">
    <TriangleAlert class="size-4 shrink-0" aria-hidden="true" />
    <span class="min-w-0 flex-1">{{ t('dashboard.baseUrlMissing') }}</span>
    <RouterLink to="/settings" class="inline-flex items-center gap-1 font-medium underline-offset-2 hover:underline">{{ t('dashboard.goSettings') }} <ArrowRight class="size-3.5" /></RouterLink>
  </div>

  <!-- Stat cards -->
  <div class="grid grid-cols-2 gap-3 lg:grid-cols-4" :class="loading ? '' : 'stagger'">
    <template v-if="loading">
      <div v-for="i in 4" :key="i" class="card p-4"><div class="skeleton h-4 w-20" /><div class="skeleton mt-3 h-7 w-12" /><div class="skeleton mt-2 h-3 w-24" /></div>
    </template>
    <component :is="c.to ? 'RouterLink' : 'div'" v-for="c in cards" v-else :key="c.label" :to="c.to" class="card block min-w-0 p-4" :class="c.to ? 'card-lift' : ''">
      <div class="flex items-center justify-between gap-2 text-[13px] text-muted">
        <span class="truncate">{{ c.label }}</span>
        <component :is="c.icon" class="size-4 shrink-0" :class="c.warn ? 'text-warn' : ''" aria-hidden="true" />
      </div>
      <div class="mt-2 text-2xl font-semibold tabular-nums tracking-tight" :class="c.warn ? 'text-warn' : ''"><CountUp :value="c.value" /></div>
      <div class="mt-0.5 truncate text-xs text-muted">{{ c.sub }}</div>
    </component>
  </div>

  <div class="mt-4 grid gap-4 lg:grid-cols-3">
    <!-- 24h chart -->
    <section class="card min-w-0 p-4 lg:col-span-2" aria-labelledby="chart-h">
      <h2 id="chart-h" class="section-title">{{ t('dashboard.chartTitle') }}</h2>
      <div v-if="loading" class="skeleton mt-4 h-36" />
      <div v-else class="mt-4">
        <div class="flex h-36 items-end gap-[3px]" role="img" :aria-label="t('dashboard.chartTitle') + '：' + stats.pulls_24h">
          <div v-for="h in stats.hourly" :key="h.hour" class="group relative flex h-full min-w-0 flex-1 items-end">
            <div class="bar-grow w-full rounded-t-[3px] transition-colors" :class="h.count ? 'bg-accent/80 group-hover:bg-accent' : 'bg-surface-2'" :style="{ height: Math.max(h.count ? 6 : 3, (h.count / maxHour) * 100) + '%' }" />
            <span class="pointer-events-none absolute bottom-full left-1/2 z-10 mb-1 hidden -translate-x-1/2 whitespace-nowrap rounded bg-fg px-1.5 py-0.5 text-[11px] text-bg group-hover:block">{{ hourLabel(h.hour) }} · {{ h.count }}</span>
          </div>
        </div>
        <div class="mt-2 flex justify-between text-[11px] text-subtle tabular-nums">
          <span>{{ hourLabel(stats.hourly[0].hour) }}</span><span>{{ hourLabel(stats.hourly[12].hour) }}</span><span>{{ hourLabel(stats.hourly[23].hour) }}</span>
        </div>
      </div>
    </section>

    <!-- Expiring -->
    <section class="card min-w-0 p-4" aria-labelledby="exp-h">
      <h2 id="exp-h" class="section-title">{{ t('dashboard.expiringTitle') }}</h2>
      <div v-if="loading" class="mt-4 space-y-3"><div v-for="i in 3" :key="i" class="skeleton h-9" /></div>
      <p v-else-if="!stats.expiring.length" class="mt-6 text-center text-sm text-muted">{{ t('dashboard.noExpiring') }}</p>
      <ul v-else class="mt-3 divide-y divide-line">
        <li v-for="s in stats.expiring" :key="s.id" class="flex items-center justify-between gap-3 py-2.5">
          <div class="min-w-0">
            <p class="truncate text-sm font-medium">{{ s.name }}</p>
            <p class="text-xs text-muted tabular-nums">{{ fmtDate(s.expire_at) }}</p>
          </div>
          <span class="badge shrink-0" :class="expired(s) ? 'badge-bad' : 'badge-warn'">{{ expired(s) ? t('dashboard.expired') : fmtRelative(s.expire_at) }}</span>
        </li>
      </ul>
    </section>
  </div>

  <!-- Recent access -->
  <section class="card mt-4 min-w-0" aria-labelledby="recent-h">
    <div class="flex items-center justify-between gap-3 px-4 pt-4">
      <h2 id="recent-h" class="section-title">{{ t('dashboard.recent') }}</h2>
      <button v-if="stats && stats.recent.length" type="button" class="btn btn-ghost btn-sm text-accent-text" @click="openLogs">{{ t('dashboard.viewAll') }}</button>
    </div>
    <div v-if="loading" class="space-y-2 p-4"><div v-for="i in 4" :key="i" class="skeleton h-8" /></div>
    <template v-else-if="!stats.recent.length">
      <EmptyState variant="cloud" :title="t('dashboard.noRecent')">
        <RouterLink to="/nodes" class="btn btn-sm">1. {{ t('dashboard.step1') }}</RouterLink>
        <RouterLink to="/subs" class="btn btn-sm">2. {{ t('dashboard.step2') }}</RouterLink>
      </EmptyState>
    </template>
    <ul v-else class="mt-2 divide-y divide-line">
      <li v-for="l in stats.recent" :key="l.id" class="grid grid-cols-[1fr_auto] gap-x-3 gap-y-0.5 px-4 py-2.5 text-sm sm:grid-cols-[minmax(0,10rem)_minmax(0,8rem)_minmax(0,1fr)_auto]">
        <span class="truncate font-medium">{{ l.sub_name || '#' + l.sub_id }}</span>
        <span class="mono truncate text-xs text-muted sm:text-[13px] max-sm:order-3">{{ maskServer(l.ip) }}</span>
        <span class="truncate text-xs text-muted sm:text-[13px] max-sm:order-4" :title="l.ua">{{ l.ua || '—' }}</span>
        <span class="text-right text-xs text-muted tabular-nums sm:text-[13px] max-sm:order-2" :title="fmtDate(l.created_at)">{{ fmtRelative(l.created_at) }}</span>
      </li>
    </ul>
  </section>

  <Modal :open="logsOpen" :title="t('dashboard.logsTitle')" size="xl" @close="logsOpen = false">
    <div v-if="logsLoading" class="space-y-2"><div v-for="i in 8" :key="i" class="skeleton h-8" /></div>
    <ul v-else class="-mx-5 divide-y divide-line">
      <li v-for="l in logsVisible" :key="l.id" class="log-row grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-4 gap-y-0.5 px-5 py-2 text-sm sm:grid-cols-[9rem_minmax(0,9rem)_minmax(0,8rem)_minmax(0,1fr)]">
        <span class="text-xs text-muted tabular-nums sm:text-[13px]">{{ fmtDate(l.created_at) }}</span>
        <span class="truncate text-right font-medium sm:text-left">{{ l.sub_name || '#' + l.sub_id }}</span>
        <span class="mono truncate text-xs text-muted">{{ l.ip }}</span>
        <span class="truncate text-right text-xs text-muted sm:text-left" :title="l.ua">{{ l.ua || '—' }}</span>
      </li>
    </ul>
  </Modal>
</template>
