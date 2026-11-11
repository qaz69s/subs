<script setup>
const props = defineProps({ modelValue: Boolean, label: String, disabled: Boolean, size: { type: String, default: 'md' } })
const emit = defineEmits(['update:modelValue'])
function toggle() { if (!props.disabled) emit('update:modelValue', !props.modelValue) }
</script>

<template>
  <button
    type="button"
    role="switch"
    :aria-checked="modelValue"
    :aria-label="label"
    :disabled="disabled"
    class="relative inline-flex shrink-0 items-center rounded-full border transition-colors"
    :class="[size === 'sm' ? 'h-5 w-9' : 'h-6 w-11', modelValue ? 'border-transparent bg-accent' : 'border-line-strong bg-surface-2', disabled ? 'opacity-50' : '']"
    @click="toggle"
  >
    <span class="inline-block rounded-full bg-white shadow-sm ring-1 ring-black/5 transition-transform"
      :class="[size === 'sm' ? 'size-3.5' : 'size-4.5', modelValue ? (size === 'sm' ? 'translate-x-[18px]' : 'translate-x-[22px]') : 'translate-x-[3px]']" />
  </button>
</template>
