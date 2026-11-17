<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, Pencil, Copy, Trash2, Lock, Eye, Link2 } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { fmtRelative, copyText } from '../composables/format'
import EmptyState from '../components/EmptyState.vue'
import { formatLabels } from '../composables/configExamples'
import { warmEditor } from '../components/cmLoader'

const router = useRouter()
const items = ref([])
const loading = ref(true)

async function load() {
  try {
    items.value = (await api.get('/templates')).items
  } catch (e) {
    toast.error(e.message)
  } finally {
    loading.value = false
  }
}
{ const c = peek('/templates'); if (c) { items.value = c.items; loading.value = false } }
onMounted(() => {
  load()
  // Have the editor page and CodeMirror ready before 新建配置 / 编辑 is tapped.
  import('./TemplateEdit.vue').catch(() => {})
  warmEditor()
})

async function duplicate(tp) {
  try {
    const c = await api.post('/templates', { name: (tp.name + t('templates.copySuffix')).slice(0, 64), format: tp.format, content: tp.content })
    toast.success(t('common.saved'))
    router.push(`/templates/${c.id}`)
  } catch (e) { toast.error(e.message) }
}

async function remove(tp) {
  const ok = await confirm({ title: t('templates.deleteTitle'), message: t('templates.deleteConfirm', { name: tp.name }), okText: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.del(`/templates/${tp.id}`)
    toast.success(t('common.deleted'))
    await load()
  } catch (e) { toast.error(e.message) }
}
const lines = (c) => c.split('\n').length
</script>

<template>
  <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
    <h1 class="page-title">{{ t('templates.title') }}</h1>
    <RouterLink to="/templates/new" class="btn btn-primary"><Plus class="size-4" aria-hidden="true" />{{ t('templates.create') }}</RouterLink>
  </div>

  <div v-if="loading" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
    <div v-for="i in 3" :key="i" class="card space-y-3 p-4"><div class="skeleton h-5 w-28" /><div class="skeleton h-3 w-40" /><div class="skeleton h-8 w-full" /></div>
  </div>
  <div v-else-if="!items.length" class="card"><EmptyState :title="t('templates.empty')" :hint="t('templates.emptyHint')" /></div>
  <ul v-else class="stagger grid gap-3 sm:grid-cols-2 md:grid-cols-1 lg:grid-cols-2 xl:grid-cols-3 3xl:grid-cols-4">
    <li v-for="tp in items" :key="tp.id" class="card card-lift flex min-w-0 flex-col p-4">
      <div class="flex items-start justify-between gap-2">
        <RouterLink :to="`/templates/${tp.id}`" class="min-w-0 truncate text-[15px] font-semibold hover:underline underline-offset-2">{{ tp.name }}</RouterLink>
        <span class="badge shrink-0">{{ formatLabels[tp.format] || 'Mihomo' }}</span>
        <span v-if="tp.builtin" class="badge badge-accent shrink-0"><Lock class="size-3" aria-hidden="true" />{{ t('templates.builtin') }}</span>
      </div>
      <p class="mt-1 text-xs text-muted">{{ lines(tp.content) }} 行 · {{ t('templates.updated', { t: fmtRelative(tp.updated_at) }) }}</p>
      <pre class="mono mt-3 line-clamp-4 overflow-hidden whitespace-pre-wrap break-all rounded-lg bg-surface-2 px-3 py-2 text-[11.5px] leading-relaxed text-muted" aria-hidden="true">{{ tp.content.split('\n').filter((l) => l && !l.startsWith('#')).slice(0, 4).join('\n') }}</pre>
      <div class="mt-4 flex items-center gap-1 border-t border-line pt-3">
        <RouterLink :to="`/templates/${tp.id}`" class="btn btn-sm mr-auto">
          <component :is="tp.builtin ? Eye : Pencil" class="size-3.5" aria-hidden="true" />{{ tp.builtin ? t('templates.preview') : t('common.edit') }}
        </RouterLink>
        <button v-if="tp.url" type="button" class="icon-btn" :data-tip="t('templates.copyShare')" :aria-label="t('templates.copyShare') + ' ' + tp.name" @click="copyText(tp.url)"><Link2 class="size-4" /></button>
        <button type="button" class="icon-btn" :class="tp.builtin ? 'tip-end' : ''" :data-tip="t('templates.duplicate')" :aria-label="t('templates.duplicate') + ' ' + tp.name" @click="duplicate(tp)"><Copy class="size-4" /></button>
        <button v-if="!tp.builtin" type="button" class="icon-btn danger tip-end" :data-tip="t('common.delete')" :aria-label="t('common.delete') + ' ' + tp.name" @click="remove(tp)"><Trash2 class="size-4" /></button>
      </div>
    </li>
  </ul>
</template>
