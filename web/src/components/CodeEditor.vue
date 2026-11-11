
<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { EditorState, Compartment } from '@codemirror/state'
import { EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection, placeholder as cmPlaceholder } from '@codemirror/view'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { syntaxHighlighting, HighlightStyle, indentOnInput, bracketMatching, foldGutter, foldKeymap, indentUnit } from '@codemirror/language'
import { searchKeymap, highlightSelectionMatches } from '@codemirror/search'
import { lintGutter, setDiagnostics } from '@codemirror/lint'
import { yaml } from '@codemirror/lang-yaml'
import { json } from '@codemirror/lang-json'
import { tags } from '@lezer/highlight'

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
let view = null
const ro = new Compartment()

// Token colours use theme variables so both light and dark meet contrast.
const highlight = HighlightStyle.define([
  { tag: [tags.propertyName, tags.definition(tags.propertyName)], color: 'var(--accent-text)' },
  { tag: [tags.string, tags.special(tags.string)], color: 'var(--ok)' },
  { tag: [tags.number, tags.bool, tags.null, tags.atom], color: 'var(--warn)' },
  { tag: [tags.comment, tags.lineComment], color: 'var(--subtle)', fontStyle: 'italic' },
  { tag: [tags.keyword, tags.operator, tags.punctuation, tags.separator, tags.squareBracket, tags.brace], color: 'var(--muted)' },
  { tag: [tags.labelName, tags.meta, tags.typeName], color: 'var(--bad)' },
])

function toDiagnostics(state, list) {
  const out = []
  for (const d of list || []) {
    const ln = Math.min(Math.max(d.line || 1, 1), state.doc.lines)
    const line = state.doc.line(ln)
    out.push({ from: line.from, to: Math.max(line.to, line.from), severity: d.severity === 'warning' || d.severity === 'info' ? d.severity : 'error', message: d.message })
  }
  return out
}

onMounted(() => {
  const state = EditorState.create({
    doc: props.modelValue,
    extensions: [
      lineNumbers(),
      foldGutter(),
      lintGutter(),
      highlightActiveLineGutter(),
      highlightActiveLine(),
      drawSelection(),
      history(),
      indentOnInput(),
      bracketMatching(),
      highlightSelectionMatches(),
      indentUnit.of('  '),
      EditorState.tabSize.of(2),
      syntaxHighlighting(highlight),
      props.language === 'json' ? json() : props.language === 'text' ? [] : yaml(),
      keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap, ...foldKeymap, indentWithTab]),
      ro.of([EditorState.readOnly.of(props.readOnly), EditorView.editable.of(!props.readOnly)]),
      props.placeholder ? cmPlaceholder(props.placeholder) : [],
      EditorView.contentAttributes.of({ 'aria-label': props.label || 'editor', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off', tabindex: '0' }),
      EditorView.lineWrapping,
      EditorView.updateListener.of((u) => {
        if (u.docChanged) emit('update:modelValue', u.state.doc.toString())
      }),
    ],
  })
  view = new EditorView({ state, parent: host.value })
  if (props.diagnostics.length) view.dispatch(setDiagnostics(view.state, toDiagnostics(view.state, props.diagnostics)))
})

watch(() => props.modelValue, (v) => {
  if (view && v !== view.state.doc.toString()) {
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: v } })
  }
})
watch(() => props.readOnly, (v) => {
  if (view) view.dispatch({ effects: ro.reconfigure([EditorState.readOnly.of(v), EditorView.editable.of(!v)]) })
})
watch(() => props.diagnostics, (d) => {
  if (view) view.dispatch(setDiagnostics(view.state, toDiagnostics(view.state, d)))
}, { deep: true })

function gotoLine(n) {
  if (!view) return
  const ln = Math.min(Math.max(n, 1), view.state.doc.lines)
  const line = view.state.doc.line(ln)
  view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: 'center' }) })
  view.focus()
}
function insertText(text) {
  if (!view) return
  const r = view.state.selection.main
  view.dispatch({ changes: { from: r.from, to: r.to, insert: text }, selection: { anchor: r.from + text.length } })
  view.focus()
}
defineExpose({ gotoLine, insertText })

onBeforeUnmount(() => { if (view) view.destroy() })
</script>

<template>
  <div ref="host" class="h-full min-h-0 overflow-hidden" />
</template>
