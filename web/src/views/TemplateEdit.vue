<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Loader2, CircleCheck, CircleAlert, TriangleAlert, Copy, Lock, WandSparkles, Link2, RotateCcw, ExternalLink } from 'lucide-vue-next'
import { api, peek } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { confirm } from '../composables/confirm'
import { copyText } from '../composables/format'
import { examples, starters, formatLabels } from '../composables/configExamples'
import CodeEditor from '../components/CodeEditor.vue'

const route = useRoute()
const router = useRouter()
const isNew = computed(() => route.params.id === 'new')
const name = ref('')
const format = ref('mihomo')
const content = ref('')
const original = ref({ name: '', content: '', format: 'mihomo' })
const builtin = ref(false)
const shareUrl = ref('')
const loading = ref(true)
const saving = ref(false)
const issues = ref([])
const validating = ref(false)
const nameError = ref('')
const subs = ref([])
const editor = ref(null)
let timer = 0
const menu = ref('') // '' | 'examples' | 'subs'

const errorsCount = computed(() => issues.value.filter((i) => i.severity === 'error').length)
const warningsCount = computed(() => issues.value.filter((i) => i.severity === 'warning').length)
const dirty = computed(() => !builtin.value && (name.value !== original.value.name || content.value !== original.value.content || format.value !== original.value.format))
const isMihomo = computed(() => format.value === 'mihomo')
const clashDeep = computed(() => shareUrl.value ? `clash://install-config?url=${encodeURIComponent(shareUrl.value)}&name=${encodeURIComponent(name.value)}` : '')

function applyTemplate(tp) {
  name.value = tp.name
  format.value = tp.format || 'mihomo'
  content.value = tp.content
  builtin.value = !!tp.builtin
  shareUrl.value = tp.url || ''
  original.value = { name: tp.name, content: tp.content, format: format.value }
}
// Fill the form synchronously from what we already know (starter text, or the
// cached config list) so the page opens without a skeleton; the network only refreshes.
function seed() {
  menu.value = ''
  const cs = peek('/subs')
  if (cs) subs.value = cs.items
  if (isNew.value) {
    const fm = ['mihomo', 'dae', 'text'].includes(route.query.format) ? route.query.format : 'mihomo'
    applyTemplate({ name: '', format: fm, content: starters[fm], builtin: false, url: '' })
    loading.value = false
    return true
  }
  const ct = peek('/templates')
  const tp = ct && ct.items.find((x) => String(x.id) === String(route.params.id))
  if (tp) { applyTemplate(tp); loading.value = false; return true }
  loading.value = true
  return false
}
let seededNow = seed() // before first paint
async function load() {
  const seeded = seededNow === null ? seed() : seededNow
  seededNow = null
  const id = route.params.id
  api.get('/subs').then((s) => { subs.value = s.items }).catch(() => {})
  try {
    if (!isNew.value) {
      const tp = await api.get(`/templates/${id}`)
      // Do not overwrite what the user already started typing.
      if (route.params.id === id && (!seeded || !dirty.value)) applyTemplate(tp)
    }
  } catch (e) {
    toast.error(e.message)
    router.replace('/templates')
    return
  } finally {
    loading.value = false
  }
}
onMounted(load)
watch(() => route.params.id, (v, o) => { if (v && v !== o && route.name === 'template-edit') load() })

let seq = 0
async function validate() {
  const my = ++seq
  validating.value = true
  try {
    const r = await api.post('/templates/validate', { format: format.value, content: content.value })
    if (my === seq) issues.value = r.issues
  } catch { /* ignore transient */ } finally {
    if (my === seq) validating.value = false
  }
}
watch([content, format], () => {
  clearTimeout(timer)
  timer = setTimeout(validate, 500)
})
onBeforeUnmount(() => clearTimeout(timer))

async function insertExample(ex) {
  menu.value = ''
  const cur = content.value.trim()
  if (cur && cur !== ex.content.trim() && !(await confirm({ title: t('templates.insertTitle'), message: t('templates.insertConfirm', { name: ex.label }) }))) return
  content.value = ex.content
}

// dae needs base64 share links; Mihomo reads the plain subscription link.
const subLink = (s) => (format.value === 'dae' ? s.url + '?target=base64' : s.url)
function insertSub(s) {
  menu.value = ''
  if (!s.url) {
    toast.error(t('subs.noBaseUrl'))
    return
  }
  const link = subLink(s)
  const ph = 'https://把这里换成订阅链接'
  if (content.value.includes(ph)) {
    const re = new RegExp(ph.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + (format.value === 'dae' ? '(\\?target=base64)?' : ''))
    content.value = content.value.replace(re, link)
  } else {
    editor.value?.insertText(link)
  }
}

async function save() {
  nameError.value = name.value.trim() ? '' : t('templates.nameRequired')
  if (nameError.value) return
  await validate()
  if (errorsCount.value) {
    toast.error(t('templates.invalid', { n: errorsCount.value }))
    return
  }
  saving.value = true
  try {
    const body = { name: name.value.trim(), format: format.value, content: content.value }
    if (isNew.value) {
      const tp = await api.post('/templates', body)
      original.value = { ...body }
      name.value = body.name
      toast.success(t('common.saved'))
      router.replace(`/templates/${tp.id}`)
    } else {
      await api.patch(`/templates/${route.params.id}`, body)
      name.value = body.name
      original.value = { ...body }
      toast.success(t('common.saved'))
    }
  } catch (e) {
    if (e.issues) issues.value = e.issues
    toast.error(e.message)
  } finally {
    saving.value = false
  }
}

async function copyAsNew() {
  try {
    const tp = await api.post('/templates', { name: (name.value + t('templates.copySuffix')).slice(0, 64), format: format.value, content: content.value })
    toast.success(t('common.saved'))
    router.push(`/templates/${tp.id}`)
  } catch (e) { toast.error(e.message) }
}

async function resetLink() {
  if (!(await confirm({ title: t('templates.resetTitle'), message: t('templates.resetConfirm'), danger: true }))) return
  try {
    const tp = await api.post(`/templates/${route.params.id}/reset-token`)
    shareUrl.value = tp.url || ''
    toast.success(t('templates.resetDone'))
  } catch (e) { toast.error(e.message) }
}

function onKey(e) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    if (!builtin.value) save()
  }
  if (e.key === 'Escape') menu.value = ''
}
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
onBeforeRouteLeave(async () => {
  if (dirty.value) return await confirm({ title: t('templates.unsaved'), message: t('templates.leaveConfirm') })
})
</script>

<template>
  <div class="mb-4 flex flex-wrap items-center gap-2">
    <RouterLink to="/templates" class="icon-btn" :aria-label="t('common.back')"><ArrowLeft class="size-4" /></RouterLink>
    <h1 class="page-title mr-auto">{{ isNew ? t('templates.newTitle') : t('templates.editorTitle') }}</h1>
    <span v-if="dirty" class="text-xs text-warn">{{ t('templates.unsaved') }}</span>
    <button v-if="builtin" type="button" class="btn btn-primary" @click="copyAsNew"><Copy class="size-4" aria-hidden="true" />{{ t('templates.copyAsNew') }}</button>
    <button v-else type="button" class="btn btn-primary" :disabled="saving || loading" @click="save"><Loader2 v-if="saving" class="size-4 animate-spin" aria-hidden="true" />{{ t('templates.save') }}</button>
  </div>

  <div v-if="loading" class="space-y-3"><div class="skeleton h-9 w-72" /><div class="skeleton h-[60dvh]" /></div>
  <template v-else>
    <div v-if="builtin" class="mb-3 flex items-center gap-2 rounded-lg bg-accent-soft px-3 py-2 text-sm text-accent-text"><Lock class="size-4 shrink-0" aria-hidden="true" />{{ t('templates.readOnly') }}</div>
    <div class="mb-3 flex flex-wrap items-end gap-3">
      <div class="min-w-0 flex-[1_1_16rem] max-w-md">
        <label class="label" for="tpl-name">{{ t('templates.name') }}</label>
        <input id="tpl-name" v-model="name" class="input" maxlength="64" :readonly="builtin" :aria-invalid="!!nameError" @input="nameError = ''" />
        <p v-if="nameError" class="field-error">{{ nameError }}</p>
      </div>
      <div class="w-36 shrink-0">
        <label class="label" for="tpl-format">{{ t('templates.format') }}</label>
        <select id="tpl-format" v-model="format" class="input" :disabled="builtin">
          <option v-for="(lb, k) in formatLabels" :key="k" :value="k">{{ lb }}</option>
        </select>
      </div>
      <div v-if="!builtin" class="flex gap-2">
        <div class="relative">
          <button type="button" class="btn btn-sm" :aria-expanded="menu === 'subs'" aria-haspopup="menu" @click="menu = menu === 'subs' ? '' : 'subs'"><Link2 class="size-3.5" aria-hidden="true" />{{ t('templates.insertSub') }}</button>
          <div v-if="menu === 'subs'" class="card absolute left-0 z-20 mt-1 w-56 p-1 shadow-lg" role="menu">
            <p v-if="!subs.length" class="px-3 py-2 text-sm text-muted">{{ t('templates.noSubs') }}</p>
            <button v-for="s in subs" :key="s.id" type="button" role="menuitem" class="block w-full truncate rounded-md px-3 py-2 text-left text-sm hover:bg-hover" @click="insertSub(s)">{{ s.name }}</button>
            <p v-if="subs.length" class="border-t border-line px-3 pt-2 pb-1 text-[11.5px] text-muted">{{ format === 'dae' ? t('templates.insertSubHintDae') : t('templates.insertSubHint') }}</p>
          </div>
        </div>
        <div class="relative">
          <button type="button" class="btn btn-sm" :aria-expanded="menu === 'examples'" aria-haspopup="menu" @click="menu = menu === 'examples' ? '' : 'examples'"><WandSparkles class="size-3.5" aria-hidden="true" />{{ t('templates.insertExample') }}</button>
          <div v-if="menu === 'examples'" class="card absolute right-0 z-20 mt-1 w-44 p-1 shadow-lg max-sm:left-0 max-sm:right-auto" role="menu">
            <button v-for="ex in examples[format]" :key="ex.key" type="button" role="menuitem" class="block w-full rounded-md px-3 py-2 text-left text-sm hover:bg-hover" @click="insertExample(ex)">{{ ex.label }}</button>
          </div>
        </div>
      </div>
    </div>

    <div v-if="!isNew" class="card mb-3 p-3">
      <label class="label" for="tpl-share">{{ t('templates.shareLink') }}</label>
      <p v-if="!shareUrl" class="text-sm text-warn">{{ t('subs.noBaseUrl') }} <RouterLink to="/settings" class="font-medium underline">{{ t('dashboard.goSettings') }}</RouterLink></p>
      <div v-else class="flex flex-wrap gap-2">
        <input id="tpl-share" :value="shareUrl" readonly class="input mono min-w-0 flex-[1_1_16rem] text-[12px]" @focus="$event.target.select()" />
        <button type="button" class="btn" @click="copyText(shareUrl)"><Copy class="size-4" aria-hidden="true" />{{ t('common.copy') }}</button>
        <a v-if="isMihomo" :href="clashDeep" class="btn"><ExternalLink class="size-4" aria-hidden="true" />{{ t('subs.importClash') }}</a>
        <button v-if="!builtin" type="button" class="btn" @click="resetLink"><RotateCcw class="size-4" aria-hidden="true" />{{ t('templates.resetLink') }}</button>
      </div>
      <p class="mt-1.5 text-xs text-muted">{{ t('templates.shareHint') }}</p>
    </div>

    <section :aria-label="t('templates.content')">
      <div class="card flex h-[calc(100dvh-22rem)] min-h-[360px] flex-col overflow-hidden">
        <div class="min-h-0 flex-1"><CodeEditor ref="editor" :key="format" v-model="content" :language="isMihomo ? 'yaml' : 'text'" :read-only="builtin" :diagnostics="issues" :label="t('templates.content')" /></div>
        <div class="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-3 py-2 text-xs" aria-live="polite">
          <Loader2 v-if="validating" class="size-3.5 animate-spin text-muted" aria-hidden="true" />
          <span v-else-if="!errorsCount && !warningsCount" class="inline-flex items-center gap-1 text-ok"><CircleCheck class="size-3.5" aria-hidden="true" />{{ t('templates.valid') }}</span>
          <span v-if="errorsCount" class="inline-flex items-center gap-1 text-bad"><CircleAlert class="size-3.5" aria-hidden="true" />{{ t('templates.invalid', { n: errorsCount }) }}</span>
          <span v-if="warningsCount" class="inline-flex items-center gap-1 text-warn"><TriangleAlert class="size-3.5" aria-hidden="true" />{{ t('templates.warnings', { n: warningsCount }) }}</span>
        </div>
        <ul v-if="errorsCount || warningsCount" class="max-h-32 overflow-y-auto border-t border-line text-xs">
          <li v-for="(is, i) in issues.filter((x) => x.severity !== 'info')" :key="i">
            <button type="button" class="flex w-full items-start gap-2 px-3 py-1.5 text-left hover:bg-hover" @click="is.line && editor.gotoLine(is.line)">
              <span class="shrink-0 tabular-nums" :class="is.severity === 'error' ? 'text-bad' : 'text-warn'">{{ is.line ? t('templates.lineN', { n: is.line }) : '—' }}</span>
              <span class="min-w-0 break-words text-fg">{{ is.message }}</span>
            </button>
          </li>
        </ul>
      </div>
    </section>
  </template>
</template>
