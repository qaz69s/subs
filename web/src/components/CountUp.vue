<script setup>
import { onBeforeUnmount, ref, watch } from 'vue'

// Animates a number from its previous value (0 on first show) to `value`.
const props = defineProps({ value: { type: Number, default: 0 }, duration: { type: Number, default: 700 } })
const shown = ref(0)
let raf = 0
const reduce = typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches

function run(from, to) {
  cancelAnimationFrame(raf)
  if (reduce || from === to || !Number.isFinite(to)) { shown.value = to; return }
  const t0 = performance.now()
  const step = (now) => {
    const p = Math.min(1, (now - t0) / props.duration)
    const e = 1 - Math.pow(1 - p, 3)
    shown.value = Math.round(from + (to - from) * e)
    if (p < 1) raf = requestAnimationFrame(step)
  }
  raf = requestAnimationFrame(step)
}
watch(() => props.value, (v, old) => run(old ?? 0, Number(v) || 0), { immediate: true })
onBeforeUnmount(() => cancelAnimationFrame(raf))
</script>

<template><span>{{ shown }}</span></template>
