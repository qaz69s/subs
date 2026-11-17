<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { computed } from 'vue'
import { loadEditor, loadedEditor } from './cmLoader'

const props = defineProps({
  modelValue: { type: String, default: '' },
  language: { type: String, default: 'yaml' },
  readOnly: Boolean,
  diagnostics: { type: Array, default: () => [] }, // [{ line, message, severity }]
  placeholder: String,
  label: String,
})
const emit = defineEmits(['update:modelValue'])
const host = ref(null)
const ready = ref(false)
let ed = null
let dead = false
let pending = [] // calls made before the editor exists


function build(m) {
  if (dead || !host.value || ed) return
  ed = m.createEditor(host.value, {
    doc: props.modelValue, language: props.language, readOnly: props.readOnly,
    placeholder: props.placeholder, label: props.label, diagnostics: props.diagnostics,
    onChange: (v) => emit('update:modelValue', v),
  })
  ready.value = true
  pending.forEach((f) => f())
  pending = []
}

// Usually the editor code is already warm (prefetched on idle): build it in the
// same frame so the page appears once, fully formed. Otherwise show a stand-in
// with the same gutter and swap after the code arrives.
onMounted(async () => {
  if (loadedEditor) return build(loadedEditor)
  build(await loadEditor())
})

const standinLines = computed(() => (props.modelValue || '').split('\n').length)

watch(() => props.modelValue, (v) => { if (ed && v !== ed.getDoc()) ed.setDoc(v) })
watch(() => props.readOnly, (v) => { if (ed) ed.setReadOnly(v) })
watch(() => props.diagnostics, (d) => { if (ed) ed.setDiagnostics(d) }, { deep: true })

const call = (f) => (ed ? f() : pending.push(f))
function gotoLine(n) { call(() => ed.gotoLine(n)) }
function insertText(text) { call(() => ed.insertText(text)) }
defineExpose({ gotoLine, insertText })

onBeforeUnmount(() => { dead = true; if (ed) ed.destroy() })
</script>

<template>
  <div class="relative h-full min-h-0 overflow-hidden">
    <div ref="host" class="h-full min-h-0" />
    <!-- Lightweight stand-in until the editor is built: same font and gutter, so nothing jumps. -->
    <div v-if="!ready" class="cm-standin absolute inset-0 flex overflow-hidden" aria-hidden="true">
      <div class="cm-standin-gutter">
        <div v-for="i in Math.min(standinLines, 80)" :key="i">{{ i }}</div>
      </div>
      <pre class="m-0 min-w-0 flex-1 whitespace-pre-wrap break-all">{{ modelValue || placeholder }}</pre>
    </div>
  </div>
</template>
