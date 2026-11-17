// All of CodeMirror lives behind this module so pages and dialogs that use the
// editor open without waiting for (or parsing) ~390 KB of editor code.
import { EditorState, Compartment } from '@codemirror/state'
import { EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection, placeholder as cmPlaceholder } from '@codemirror/view'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { syntaxHighlighting, HighlightStyle, indentOnInput, bracketMatching, foldGutter, foldKeymap, indentUnit } from '@codemirror/language'
import { searchKeymap, highlightSelectionMatches } from '@codemirror/search'
import { lintGutter, setDiagnostics } from '@codemirror/lint'
import { yaml } from '@codemirror/lang-yaml'
import { json } from '@codemirror/lang-json'
import { tags } from '@lezer/highlight'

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

const roState = (v) => [EditorState.readOnly.of(v), EditorView.editable.of(!v)]

export function createEditor(parent, { doc, language, readOnly, placeholder, label, diagnostics, onChange }) {
  const ro = new Compartment()
  const state = EditorState.create({
    doc,
    extensions: [
      lineNumbers(), foldGutter(), lintGutter(), highlightActiveLineGutter(), highlightActiveLine(), drawSelection(), history(),
      indentOnInput(), bracketMatching(), highlightSelectionMatches(), indentUnit.of('  '), EditorState.tabSize.of(2),
      syntaxHighlighting(highlight),
      language === 'json' ? json() : language === 'text' ? [] : yaml(),
      keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap, ...foldKeymap, indentWithTab]),
      ro.of(roState(readOnly)),
      placeholder ? cmPlaceholder(placeholder) : [],
      EditorView.contentAttributes.of({ 'aria-label': label || 'editor', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off', tabindex: '0' }),
      EditorView.lineWrapping,
      EditorView.updateListener.of((u) => { if (u.docChanged) onChange(u.state.doc.toString()) }),
    ],
  })
  const view = new EditorView({ state, parent })
  const api = {
    view,
    getDoc: () => view.state.doc.toString(),
    setDoc: (v) => view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: v } }),
    setReadOnly: (v) => view.dispatch({ effects: ro.reconfigure(roState(v)) }),
    setDiagnostics: (d) => view.dispatch(setDiagnostics(view.state, toDiagnostics(view.state, d))),
    gotoLine(n) {
      const ln = Math.min(Math.max(n, 1), view.state.doc.lines)
      const line = view.state.doc.line(ln)
      view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: 'center' }) })
      view.focus()
    },
    insertText(text) {
      const r = view.state.selection.main
      view.dispatch({ changes: { from: r.from, to: r.to, insert: text }, selection: { anchor: r.from + text.length } })
      view.focus()
    },
    destroy: () => view.destroy(),
  }
  if (diagnostics && diagnostics.length) api.setDiagnostics(diagnostics)
  return api
}
