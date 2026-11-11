<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { Loader2 } from 'lucide-vue-next'
import Modal from './Modal.vue'
import Switch from './Switch.vue'
import TagInput from './TagInput.vue'
import CodeEditor from './CodeEditor.vue'
import { api } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'
import { nodeTypes, typeInfo, yamlSkeleton } from '../composables/format'

const props = defineProps({ open: Boolean, node: Object, tags: { type: Array, default: () => [] } })
const emit = defineEmits(['close', 'saved'])
const isNew = computed(() => !props.node || !props.node.id)
const f = reactive({ link: '', name: '', type: 'trojan', server: '', port: 443, params: '{}', tags: [], enabled: true, sort: 0, yaml: '' })
const errors = reactive({})
const busy = ref(false)
const loadingYaml = ref(false)
const serverError = ref('')
const mode = ref('form') // form | yaml
const yamlDirty = ref(false)
let lastTemplate = ''

const info = computed(() => typeInfo[f.type] || {})
const schemesHint = computed(() => (info.value.schemes && info.value.schemes.length
  ? t('nodes.linkSchemes', { s: info.value.schemes.map((x) => x + '://').join('  ') })
  : t('nodes.yamlOnly')))

const paramsTemplate = (type) => JSON.stringify((typeInfo[type] || typeInfo.trojan).params, null, 2)

watch(() => props.open, (v) => {
  if (!v) return
  Object.keys(errors).forEach((k) => delete errors[k])
  serverError.value = ''
  mode.value = 'form'
  yamlDirty.value = false
  const n = props.node
  lastTemplate = paramsTemplate('trojan')
  Object.assign(f, n && n.id
    ? { link: '', name: n.name, type: n.type, server: n.server, port: n.port, params: JSON.stringify(n.params, null, 2), tags: [...n.tags], enabled: n.enabled, sort: n.sort, yaml: '' }
    : { link: '', name: '', type: 'trojan', server: '', port: 443, params: lastTemplate, tags: [], enabled: true, sort: 0, yaml: '' })
})

// A new node's params follow the selected type until the user edits them.
watch(() => f.type, (ty) => {
  if (!isNew.value) return
  if (f.params.trim() === lastTemplate.trim() || f.params.trim() === '{}' || !f.params.trim()) {
    lastTemplate = paramsTemplate(ty)
    f.params = lastTemplate
  }
})

async function switchMode(m) {
  if (m === mode.value) return
  serverError.value = ''
  mode.value = m
  if (m !== 'yaml' || yamlDirty.value) return
  if (isNew.value) {
    f.yaml = yamlSkeleton(f.type, f.name.trim(), f.server.trim(), f.port)
    return
  }
  loadingYaml.value = true
  try {
    f.yaml = (await api.get(`/nodes/${props.node.id}/yaml`)).yaml
  } catch (e) {
    serverError.value = e.message
  } finally {
    loadingYaml.value = false
  }
}

function onTabKey(e) {
  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
    const next = mode.value === 'form' ? 'yaml' : 'form'
    switchMode(next)
    e.currentTarget.parentElement.querySelector(`[data-tab="${next}"]`)?.focus()
  }
}

function validate() {
  Object.keys(errors).forEach((k) => delete errors[k])
  if (mode.value === 'yaml') {
    if (!f.yaml.trim()) errors.yaml = t('nodes.yamlRequired')
    return Object.keys(errors).length === 0
  }
  const useLink = f.link.trim() !== ''
  if (f.name.length > 128) errors.name = t('nodes.nameTooLong')
  if (!useLink) {
    if (!info.value.serverless) {
      if (!f.server.trim()) errors.server = t('nodes.serverRequired')
      const p = Number(f.port)
      const portOk = Number.isInteger(p) && p >= 1 && p <= 65535
      if (!portOk && !(info.value.portOptional && (f.port === '' || p === 0))) errors.port = t('nodes.portInvalid')
    }
    try {
      const o = JSON.parse(f.params)
      if (!o || typeof o !== 'object' || Array.isArray(o)) throw new Error()
    } catch { errors.params = t('nodes.paramsInvalid') }
  }
  return Object.keys(errors).length === 0
}

async function save() {
  if (!validate()) return
  busy.value = true
  serverError.value = ''
  const body = { tags: f.tags, enabled: f.enabled }
  if (mode.value === 'yaml') {
    body.yaml = f.yaml
  } else {
    if (f.name.trim()) body.name = f.name.trim()
    if (f.link.trim()) body.link = f.link.trim()
    else {
      const serverless = info.value.serverless
      Object.assign(body, { type: f.type, server: serverless ? '' : f.server.trim(), port: serverless ? 0 : Number(f.port) || 0, params: JSON.parse(f.params) })
    }
  }
  if (!isNew.value) body.sort = Number(f.sort) || 0
  try {
    if (isNew.value) await api.post('/nodes', body)
    else await api.patch(`/nodes/${props.node.id}`, body)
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
  <Modal :open="open" :title="isNew ? t('nodes.createTitle') : t('nodes.editTitle')" size="lg" @close="emit('close')">
    <form class="space-y-4" novalidate @submit.prevent="save">
      <div v-if="serverError" class="rounded-lg bg-bad-soft px-3 py-2 text-sm break-words text-bad" role="alert">{{ serverError }}</div>
      <div class="flex gap-1 rounded-lg bg-surface-2 p-1" role="tablist" :aria-label="t('nodes.editMode')">
        <button v-for="m in ['form', 'yaml']" :key="m" type="button" role="tab" :data-tab="m" class="flex-1 rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
          :class="mode === m ? 'bg-surface text-fg shadow-sm' : 'text-muted hover:text-fg'" :aria-selected="mode === m" :tabindex="mode === m ? 0 : -1"
          @click="switchMode(m)" @keydown="onTabKey">{{ m === 'form' ? t('nodes.tabForm') : t('nodes.tabYaml') }}</button>
      </div>

      <template v-if="mode === 'form'">
        <div>
          <label class="label" for="ne-link">{{ t('nodes.link') }} <span class="font-normal text-muted">（{{ t('common.optional') }}）</span></label>
          <input id="ne-link" v-model="f.link" class="input mono text-[12.5px]" placeholder="vless://… / anytls://… / wireguard://…" spellcheck="false" autocapitalize="off" />
          <p class="hint">{{ t('nodes.linkHint') }}</p>
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="sm:col-span-2">
            <label class="label" for="ne-name">{{ t('common.name') }}</label>
            <input id="ne-name" v-model="f.name" class="input" maxlength="128" :aria-invalid="!!errors.name" />
            <p v-if="errors.name" class="field-error">{{ errors.name }}</p>
            <p v-else class="hint">{{ t('nodes.nameHint') }}</p>
          </div>
          <template v-if="!f.link.trim()">
            <div class="min-w-0">
              <label class="label" for="ne-type">{{ t('nodes.type') }}</label>
              <select id="ne-type" v-model="f.type" class="input">
                <option v-for="ty in nodeTypes" :key="ty.type" :value="ty.type">{{ ty.label }}</option>
              </select>
              <p class="hint break-words">{{ schemesHint }}</p>
            </div>
            <div v-if="!info.serverless" class="grid grid-cols-[minmax(0,1fr)_6rem] gap-2">
              <div class="min-w-0">
                <label class="label" for="ne-server">{{ t('nodes.server') }}</label>
                <input id="ne-server" v-model="f.server" class="input mono" spellcheck="false" autocapitalize="off" :aria-invalid="!!errors.server" />
                <p v-if="errors.server" class="field-error">{{ errors.server }}</p>
              </div>
              <div>
                <label class="label" for="ne-port">{{ t('nodes.port') }}</label>
                <input id="ne-port" v-model="f.port" type="number" min="0" max="65535" inputmode="numeric" class="input mono" :aria-invalid="!!errors.port" />
                <p v-if="errors.port" class="field-error">{{ errors.port }}</p>
              </div>
              <p v-if="info.portOptional" class="hint col-span-2">{{ t('nodes.portOptionalHint') }}</p>
            </div>
            <p v-else class="hint self-center">{{ t('nodes.serverlessHint') }}</p>
          </template>
          <div class="sm:col-span-2">
            <label class="label" for="ne-tags">{{ t('common.tags') }}</label>
            <TagInput id="ne-tags" v-model="f.tags" :suggestions="tags" placeholder="HK, IPLC" />
          </div>
          <div v-if="!isNew">
            <label class="label" for="ne-sort">{{ t('nodes.sort') }}</label>
            <input id="ne-sort" v-model="f.sort" type="number" class="input mono" />
            <p class="hint">{{ t('nodes.sortHint') }}</p>
          </div>
          <div class="flex items-center gap-3" :class="isNew ? 'sm:col-span-2' : 'self-center'">
            <Switch v-model="f.enabled" :label="t('common.enabled')" />
            <span class="text-sm">{{ t('common.enabled') }}</span>
          </div>
        </div>
        <div v-if="!f.link.trim()">
          <span class="label">{{ t('nodes.params') }}</span>
          <div class="h-56 overflow-hidden rounded-lg border border-line" :class="errors.params ? 'border-bad' : ''">
            <CodeEditor v-model="f.params" language="json" :label="t('nodes.params')" />
          </div>
          <p v-if="errors.params" class="field-error">{{ errors.params }}</p>
        </div>
        <div v-if="!isNew && node.raw">
          <span class="label">{{ t('nodes.raw') }}</span>
          <p class="mono break-all rounded-lg bg-surface-2 px-3 py-2 text-xs text-muted">{{ node.raw }}</p>
        </div>
      </template>

      <template v-else>
        <div>
          <span class="label">{{ t('nodes.yamlLabel') }}</span>
          <div class="relative h-80 overflow-hidden rounded-lg border border-line" :class="errors.yaml ? 'border-bad' : ''">
            <div v-if="loadingYaml" class="absolute inset-0 z-10 flex items-center justify-center bg-surface/70 text-sm text-muted"><Loader2 class="mr-2 size-4 animate-spin" aria-hidden="true" />{{ t('common.loading') }}</div>
            <CodeEditor v-model="f.yaml" language="yaml" :label="t('nodes.yamlLabel')" @update:model-value="yamlDirty = true" />
          </div>
          <p v-if="errors.yaml" class="field-error">{{ errors.yaml }}</p>
          <p v-else class="hint">{{ t('nodes.yamlHint') }}</p>
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="sm:col-span-2">
            <label class="label" for="ne-tags-y">{{ t('common.tags') }}</label>
            <TagInput id="ne-tags-y" v-model="f.tags" :suggestions="tags" placeholder="HK, IPLC" />
          </div>
          <div class="flex items-center gap-3 sm:col-span-2">
            <Switch v-model="f.enabled" :label="t('common.enabled')" />
            <span class="text-sm">{{ t('common.enabled') }}</span>
          </div>
        </div>
      </template>
      <button type="submit" class="hidden" />
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button type="button" class="btn btn-primary" :disabled="busy || loadingYaml" @click="save"><Loader2 v-if="busy" class="size-4 animate-spin" aria-hidden="true" />{{ t('common.save') }}</button>
    </template>
  </Modal>
</template>
