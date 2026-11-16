<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { Loader2, Search } from 'lucide-vue-next'
import Modal from './Modal.vue'
import Switch from './Switch.vue'
import { api } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { toLocalInput, fromLocalInput, typeLabels } from '../composables/format'

const props = defineProps({ open: Boolean, sub: Object, templates: Array, nodes: Array, tags: Object })
const emit = defineEmits(['close', 'saved'])
const GB = 1024 ** 3
const isNew = computed(() => !props.sub)
const f = reactive({ name: '', note: '', template_id: 0, default_format: 'auto', node_scope: 'all', scope_tags: [], node_ids: [], expire: '', total: 0, used: 0, enabled: true })
const errors = reactive({})
const busy = ref(false)
const serverError = ref('')
const nodeQ = ref('')
const tagList = computed(() => Object.keys(props.tags || {}).sort())

watch(() => props.open, (v) => {
  if (!v) return
  Object.keys(errors).forEach((k) => delete errors[k])
  serverError.value = ''
  nodeQ.value = ''
  const s = props.sub
  Object.assign(f, s
    ? { name: s.name, note: s.note, template_id: s.template_id, default_format: s.default_format || 'auto', node_scope: s.node_scope, scope_tags: [...s.scope_tags], node_ids: [...s.node_ids], expire: toLocalInput(s.expire_at), total: +(s.traffic_total / GB).toFixed(2), used: +(s.traffic_used / GB).toFixed(2), enabled: s.enabled }
    : { name: '', note: '', template_id: 0, default_format: 'auto', node_scope: 'all', scope_tags: [], node_ids: [], expire: '', total: 0, used: 0, enabled: true })
})


const nodeList = computed(() => {
  const q = nodeQ.value.trim().toLowerCase()
  return (props.nodes || []).filter((n) => !q || n.name.toLowerCase().includes(q) || n.tags.some((x) => x.toLowerCase().includes(q)))
})
// Ignore ids of nodes that were deleted since this sub was saved.
const liveNodeIds = computed(() => {
  const have = new Set((props.nodes || []).map((n) => n.id))
  return f.node_ids.filter((id) => have.has(id))
})
function toggleTag(tg) {
  const i = f.scope_tags.indexOf(tg)
  i >= 0 ? f.scope_tags.splice(i, 1) : f.scope_tags.push(tg)
}
function toggleNode(id) {
  const i = f.node_ids.indexOf(id)
  i >= 0 ? f.node_ids.splice(i, 1) : f.node_ids.push(id)
}
function selectVisible(on) {
  const set = new Set(f.node_ids)
  nodeList.value.forEach((n) => (on ? set.add(n.id) : set.delete(n.id)))
  f.node_ids = [...set]
}
function plusDays(d) {
  const base = f.expire && new Date(f.expire) > new Date() ? new Date(f.expire) : new Date()
  base.setDate(base.getDate() + d)
  f.expire = toLocalInput(base.toISOString())
}

function validate() {
  Object.keys(errors).forEach((k) => delete errors[k])
  if (!f.name.trim()) errors.name = t('subs.nameRequired')
  if (f.node_scope === 'groups' && !f.scope_tags.length) errors.scope = t('subs.groupsRequired')
  if (f.node_scope === 'manual' && !liveNodeIds.value.length) errors.scope = t('subs.nodesRequired')
  if (!(Number(f.total) >= 0)) errors.total = t('subs.trafficInvalid')
  if (!(Number(f.used) >= 0)) errors.used = t('subs.trafficInvalid')
  return !Object.keys(errors).length
}

async function save() {
  if (!validate()) return
  busy.value = true
  serverError.value = ''
  const body = {
    name: f.name.trim(), note: f.note, template_id: 0, default_format: 'auto', node_scope: f.node_scope,
    scope_tags: f.scope_tags, node_ids: liveNodeIds.value, expire_at: fromLocalInput(f.expire),
    traffic_total: Math.round(Number(f.total) * GB), traffic_used: Math.round(Number(f.used) * GB), enabled: f.enabled,
  }
  try {
    if (isNew.value) await api.post('/subs', body)
    else await api.patch(`/subs/${props.sub.id}`, body)
    toast.success(t('common.saved'))
    emit('saved')
    emit('close')
  } catch (e) {
    serverError.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Modal :open="open" :title="isNew ? t('subs.createTitle') : t('subs.editTitle')" size="lg" @close="emit('close')">
    <form class="space-y-4" novalidate @submit.prevent="save">
      <div v-if="serverError" class="rounded-lg bg-bad-soft px-3 py-2 text-sm text-bad" role="alert">{{ serverError }}</div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="sm:col-span-2">
          <label class="label" for="se-name">{{ t('subs.name') }}</label>
          <input id="se-name" v-model="f.name" class="input" maxlength="64" autofocus :aria-invalid="!!errors.name" @input="errors.name = ''" />
          <p v-if="errors.name" class="field-error">{{ errors.name }}</p>
        </div>
        <div class="sm:col-span-2">
          <label class="label" for="se-note">{{ t('subs.note') }} <span class="font-normal text-muted">（{{ t('common.optional') }}）</span></label>
          <input id="se-note" v-model="f.note" class="input" maxlength="500" />
        </div>
      </div>

      <fieldset>
        <legend class="label">{{ t('subs.scope') }}</legend>
        <div class="inline-flex rounded-lg border border-line bg-surface-2 p-0.5" role="radiogroup">
          <button v-for="sc in ['all', 'groups', 'manual']" :key="sc" type="button" role="radio" :aria-checked="f.node_scope === sc"
            class="h-8 rounded-md px-3 text-[13px] font-medium transition-colors" :class="f.node_scope === sc ? 'bg-surface text-fg shadow-sm' : 'text-muted hover:text-fg'"
            @click="f.node_scope = sc; errors.scope = ''">{{ t('subs.scope' + sc[0].toUpperCase() + sc.slice(1)) }}</button>
        </div>
        <div v-if="f.node_scope === 'groups'" class="mt-3">
          <p v-if="!tagList.length" class="text-sm text-muted">{{ t('subs.noGroups') }}</p>
          <div v-else class="flex flex-wrap gap-1.5">
            <button v-for="tg in tagList" :key="tg" type="button" :aria-pressed="f.scope_tags.includes(tg)"
              class="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-[13px] transition-colors"
              :class="f.scope_tags.includes(tg) ? 'border-accent bg-accent-soft text-accent-text' : 'border-line text-muted hover:border-line-strong hover:text-fg'"
              @click="toggleTag(tg); errors.scope = ''">{{ tg }} <span class="text-xs opacity-70">{{ tags[tg] }}</span></button>
          </div>
        </div>
        <div v-if="f.node_scope === 'manual'" class="mt-3 rounded-lg border border-line">
          <div class="flex flex-wrap items-center gap-2 border-b border-line p-2">
            <div class="relative min-w-0 flex-1">
              <Search class="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-subtle" aria-hidden="true" />
              <input v-model="nodeQ" type="search" class="input h-8 pl-7 text-[13px]" :placeholder="t('subs.nodeSearch')" :aria-label="t('subs.nodeSearch')" />
            </div>
            <span class="text-xs text-muted tabular-nums">{{ t('subs.selectedNodes', { n: liveNodeIds.length, total: nodes.length }) }}</span>
            <button type="button" class="btn btn-sm" @click="selectVisible(true)">{{ t('common.selectAll') }}</button>
            <button type="button" class="btn btn-sm" @click="selectVisible(false)">{{ t('common.clearSelection') }}</button>
          </div>
          <ul class="max-h-56 overflow-y-auto">
            <li v-for="n in nodeList" :key="n.id">
              <label class="flex cursor-pointer items-center gap-2.5 px-3 py-1.5 text-sm hover:bg-hover">
                <input type="checkbox" class="checkbox" :checked="f.node_ids.includes(n.id)" @change="toggleNode(n.id); errors.scope = ''" />
                <span class="min-w-0 flex-1 truncate" :class="n.enabled ? '' : 'text-muted line-through'">{{ n.name }}</span>
                <span class="badge">{{ typeLabels[n.type] }}</span>
              </label>
            </li>
          </ul>
        </div>
        <p v-if="errors.scope" class="field-error">{{ errors.scope }}</p>
      </fieldset>

      <div>
        <label class="label" for="se-exp">{{ t('subs.expireAt') }}</label>
        <div class="flex flex-wrap items-center gap-2">
          <input id="se-exp" v-model="f.expire" type="datetime-local" class="input w-auto min-w-0 flex-[1_1_13rem]" />
          <div class="flex flex-wrap gap-1.5">
            <button type="button" class="btn btn-sm" @click="plusDays(30)">{{ t('subs.plus30') }}</button>
            <button type="button" class="btn btn-sm" @click="plusDays(90)">{{ t('subs.plus90') }}</button>
            <button type="button" class="btn btn-sm" @click="plusDays(365)">{{ t('subs.plus365') }}</button>
            <button type="button" class="btn btn-sm" @click="f.expire = ''">{{ t('subs.expireNever') }}</button>
          </div>
        </div>
      </div>

      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="label" for="se-total">{{ t('subs.trafficTotal') }}</label>
          <input id="se-total" v-model="f.total" type="number" min="0" step="any" inputmode="decimal" class="input tabular-nums" :aria-invalid="!!errors.total" />
          <p v-if="errors.total" class="field-error">{{ errors.total }}</p>
        </div>
        <div>
          <label class="label" for="se-used">{{ t('subs.trafficUsed') }}</label>
          <input id="se-used" v-model="f.used" type="number" min="0" step="any" inputmode="decimal" class="input tabular-nums" :aria-invalid="!!errors.used" />
          <p v-if="errors.used" class="field-error">{{ errors.used }}</p>
        </div>
        <p class="hint col-span-2 -mt-2">{{ t('subs.trafficHint') }}</p>
      </div>

      <div class="flex items-center gap-3">
        <Switch v-model="f.enabled" :label="t('subs.enabledLabel')" />
        <span class="text-sm">{{ t('subs.enabledLabel') }}</span>
      </div>
      <button type="submit" class="hidden" />
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button type="button" class="btn btn-primary" :disabled="busy" @click="save"><Loader2 v-if="busy" class="size-4 animate-spin" aria-hidden="true" />{{ t('common.save') }}</button>
    </template>
  </Modal>
</template>
