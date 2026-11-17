<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { loadEditor } from './cmLoader'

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


// Wait until the opening page/dialog animation is over (and the browser has
// painted it) before building the editor, so the slide-in stays smooth.
const afterPaint = () => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

onMounted(async () => {
  const [m] = await Promise.all([loadEditor(), sleep(230)])
  await afterPaint()
  if (dead || !host.value) return
  ed = m.createEditor(host.value, {
    doc: props.modelValue, language: props.language, readOnly: props.readOnly,
    placeholder: props.placeholder, label: props.label, diagnostics: props.diagnostics,
    onChange: (v) => emit('update:modelValue', v),
  })
  ready.value = true
  pending.forEach((f) => f())
  pending = []
})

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
    <pre v-if="!ready" class="cm-standin mono absolute inset-0 m-0 overflow-hidden whitespace-pre-wrap break-all" aria-hidden="true">{{ modelValue || placeholder }}</pre>
  </div>
</template>
