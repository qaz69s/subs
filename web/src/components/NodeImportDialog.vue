<script setup>
import { ref, watch } from 'vue'
import { Loader2, CircleCheck, CircleAlert } from 'lucide-vue-next'
import Modal from './Modal.vue'
import TagInput from './TagInput.vue'
import { api } from '../api'
import { t } from '../i18n'
import { toast } from '../composables/toast'

const props = defineProps({ open: Boolean, tags: { type: Array, default: () => [] } })
const emit = defineEmits(['close', 'imported'])
const text = ref('')
const extra = ref([])
const busy = ref(false)
const result = ref(null)
const error = ref('')

watch(() => props.open, (v) => { if (v) { result.value = null; error.value = '' } })

async function submit() {
  if (!text.value.trim()) { error.value = t('nodes.importEmpty'); return }
  busy.value = true
  error.value = ''
  try {
    const r = await api.post('/nodes/import', { text: text.value, tags: extra.value })
    result.value = r
    if (r.ok.length) {
      toast.success(t('nodes.importResult', { ok: r.ok.length, failed: r.failed.length }))
      emit('imported')
    }
    if (!r.failed.length) text.value = ''
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function again() { result.value = null }
</script>

<template>
  <Modal :open="open" :title="t('nodes.importTitle')" size="lg" @close="emit('close')">
    <div v-if="!result" class="space-y-4">
      <div>
        <label class="label" for="imp-text">{{ t('nodes.importText') }}</label>
        <textarea id="imp-text" v-model="text" rows="10" class="input mono text-[12.5px]" :placeholder="t('nodes.importPlaceholder')" spellcheck="false" autocapitalize="off" autofocus :aria-invalid="!!error" @input="error = ''" />
        <p v-if="error" class="field-error" role="alert">{{ error }}</p>
      </div>
      <div>
        <label class="label" for="imp-tags">{{ t('nodes.importTags') }}</label>
        <TagInput id="imp-tags" v-model="extra" :suggestions="tags" placeholder="IPLC, 0.5x" />
        <p class="hint">{{ t('nodes.importTagsHint') }}</p>
      </div>
    </div>
    <div v-else class="space-y-4">
      <div class="flex items-center gap-2.5 rounded-lg px-3 py-2.5 text-sm" :class="result.failed.length ? 'bg-warn-soft text-warn' : 'bg-ok-soft text-ok'">
        <component :is="result.failed.length ? CircleAlert : CircleCheck" class="size-4 shrink-0" aria-hidden="true" />
        {{ result.ok.length || result.failed.length ? t('nodes.importResult', { ok: result.ok.length, failed: result.failed.length }) : t('nodes.importNone') }}
      </div>
      <div v-if="result.failed.length">
        <h3 class="mb-2 text-[13px] font-medium">{{ t('nodes.importFailedTitle') }}</h3>
        <ul class="divide-y divide-line rounded-lg border border-line">
          <li v-for="f in result.failed" :key="f.line" class="px-3 py-2 text-sm">
            <div class="flex flex-wrap items-baseline gap-x-2">
              <span class="badge badge-bad">{{ t('nodes.line', { n: f.line }) }}</span>
              <span class="text-fg">{{ f.reason }}</span>
            </div>
            <p class="mono mt-1 truncate text-xs text-muted" :title="f.text">{{ f.text }}</p>
          </li>
        </ul>
      </div>
      <ul v-if="result.ok.length" class="flex flex-wrap gap-1.5">
        <li v-for="n in result.ok.slice(0, 30)" :key="n.id" class="badge">{{ n.name }}</li>
        <li v-if="result.ok.length > 30" class="badge">+{{ result.ok.length - 30 }}</li>
      </ul>
    </div>
    <template #footer>
      <template v-if="!result">
        <button type="button" class="btn" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" :disabled="busy" @click="submit"><Loader2 v-if="busy" class="size-4 animate-spin" aria-hidden="true" />{{ t('nodes.importSubmit') }}</button>
      </template>
      <template v-else>
        <button type="button" class="btn" @click="again">{{ t('nodes.importAgain') }}</button>
        <button type="button" class="btn btn-primary" @click="emit('close')">{{ t('common.close') }}</button>
      </template>
    </template>
  </Modal>
</template>
