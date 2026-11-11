<script setup>
import { ref, watch } from 'vue'
import { Copy } from 'lucide-vue-next'
import Modal from './Modal.vue'
import CodeEditor from './CodeEditor.vue'
import { api } from '../api'
import { t } from '../i18n'
import { copyText } from '../composables/format'

const props = defineProps({ sub: Object })
const emit = defineEmits(['close'])
const target = ref('clash')
const content = ref('')
const loading = ref(false)
const error = ref('')

async function load() {
  if (!props.sub) return
  loading.value = true
  error.value = ''
  try {
    const r = await api.get(`/subs/${props.sub.id}/preview?target=${target.value}`)
    content.value = r.content
  } catch (e) {
    error.value = e.message
    content.value = ''
  } finally {
    loading.value = false
  }
}
watch(() => props.sub, (v) => {
  if (!v) return
  if (target.value === 'clash') load()
  else target.value = 'clash' // the target watcher loads
})
watch(target, load)
</script>

<template>
  <Modal :open="!!sub" :title="sub ? t('subs.previewTitle', { name: sub.name }) : ''" size="xl" @close="emit('close')">
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <div class="inline-flex rounded-lg border border-line bg-surface-2 p-0.5" role="radiogroup" :aria-label="t('subs.defaultFormat')">
        <button v-for="f in ['clash', 'base64']" :key="f" type="button" role="radio" :aria-checked="target === f"
          class="h-7 rounded-md px-3 text-[13px] font-medium" :class="target === f ? 'bg-surface text-fg shadow-sm' : 'text-muted hover:text-fg'" @click="target = f">
          {{ f === 'clash' ? t('subs.formatClash') : t('subs.formatPlain') }}
        </button>
      </div>
      <p v-if="target === 'base64'" class="text-xs text-muted">{{ t('subs.plainHintShort') }}</p>
      <button type="button" class="btn btn-sm ml-auto" :disabled="!content" @click="copyText(content)"><Copy class="size-3.5" aria-hidden="true" />{{ t('common.copy') }}</button>
    </div>
    <div v-if="error" class="rounded-lg bg-bad-soft px-3 py-2 text-sm text-bad" role="alert">{{ error }}</div>
    <div v-else-if="loading" class="skeleton h-[60dvh]" />
    <div v-else class="h-[60dvh] overflow-hidden rounded-lg border border-line">
      <CodeEditor :key="target" :model-value="content" read-only :label="t('subs.preview')" />
    </div>
  </Modal>
</template>
