<script setup>
import { ref } from 'vue'
import { X } from 'lucide-vue-next'

const props = defineProps({ modelValue: { type: Array, default: () => [] }, suggestions: { type: Array, default: () => [] }, placeholder: String, id: String })
const emit = defineEmits(['update:modelValue'])
const text = ref('')
const listId = 'tl' + Math.random().toString(36).slice(2, 8)

function add(v) {
  const parts = String(v).split(/[,，\s]+/).map((s) => s.trim()).filter(Boolean)
  const cur = [...props.modelValue]
  for (const p of parts) {
    if (p.length <= 32 && !cur.some((x) => x.toLowerCase() === p.toLowerCase())) cur.push(p)
  }
  emit('update:modelValue', cur.slice(0, 16))
  text.value = ''
}
function remove(i) {
  const cur = [...props.modelValue]
  cur.splice(i, 1)
  emit('update:modelValue', cur)
}
function onKey(e) {
  if (e.key === 'Enter' || e.key === ',' || e.key === '，') {
    if (text.value.trim()) { e.preventDefault(); add(text.value) }
  } else if (e.key === 'Backspace' && !text.value && props.modelValue.length) {
    remove(props.modelValue.length - 1)
  }
}
</script>

<template>
  <div class="input flex h-auto min-h-9 flex-wrap items-center gap-1.5 py-1.5 focus-within:border-accent">
    <span v-for="(tag, i) in modelValue" :key="tag" class="badge badge-accent h-6 gap-1 pr-1 text-xs">
      {{ tag }}
      <button type="button" class="rounded p-0.5 hover:bg-black/10" :aria-label="'移除 ' + tag" @click="remove(i)"><X class="size-3" /></button>
    </span>
    <input :id="id" v-model="text" :list="listId" class="min-w-[6rem] flex-1 bg-transparent text-sm outline-none placeholder:text-subtle" :placeholder="modelValue.length ? '' : placeholder" @keydown="onKey" @blur="text.trim() && add(text)" />
    <datalist :id="listId"><option v-for="s in suggestions" :key="s" :value="s" /></datalist>
  </div>
</template>
