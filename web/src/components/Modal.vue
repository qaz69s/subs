<script setup>
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { X } from 'lucide-vue-next'
import { t } from '../i18n'

const props = defineProps({
  open: Boolean,
  title: { type: String, default: '' },
  size: { type: String, default: 'md' }, // sm | md | lg | xl
  dismissible: { type: Boolean, default: true },
})
const emit = defineEmits(['close'])
const panel = ref(null)
let lastFocus = null
const titleId = 'm' + Math.random().toString(36).slice(2, 8)

const widths = { sm: 'sm:max-w-sm', md: 'sm:max-w-lg', lg: 'sm:max-w-2xl', xl: 'sm:max-w-4xl' }

function focusables() {
  return panel.value ? [...panel.value.querySelectorAll('a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"]),.cm-content')].filter((el) => el.offsetParent !== null) : []
}

function onKey(e) {
  if (!props.open) return
  if (e.key === 'Escape' && props.dismissible) {
    e.stopPropagation()
    emit('close')
  } else if (e.key === 'Tab') {
    const f = focusables()
    if (!f.length) return
    const first = f[0]
    const last = f[f.length - 1]
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus() }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus() }
  }
}

watch(() => props.open, async (v) => {
  if (v) {
    lastFocus = document.activeElement
    document.addEventListener('keydown', onKey, true)
    document.body.style.overflow = 'hidden'
    await nextTick()
    const auto = panel.value && panel.value.querySelector('[autofocus]')
    ;(auto || focusables()[0] || panel.value)?.focus()
  } else {
    document.removeEventListener('keydown', onKey, true)
    document.body.style.overflow = ''
    if (lastFocus && lastFocus.focus) lastFocus.focus()
  }
}, { immediate: true })

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey, true)
  document.body.style.overflow = ''
})
</script>

<template>
  <Teleport to="body">
    <Transition enter-active-class="transition duration-150 ease-out" enter-from-class="opacity-0" leave-active-class="transition duration-100 ease-in" leave-to-class="opacity-0">
      <div v-if="open" class="fixed inset-0 z-50 flex items-end justify-center bg-black/40 sm:items-center sm:p-4 backdrop-blur-[2px]" @mousedown.self="dismissible && emit('close')">
        <div
          ref="panel"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="title ? titleId : undefined"
          tabindex="-1"
          class="flex max-h-[92dvh] w-full flex-col rounded-t-2xl border border-line bg-surface sm:rounded-xl outline-none"
          :class="widths[size]"
          style="box-shadow: var(--shadow-lg)"
        >
          <header v-if="title || $slots.header" class="flex items-center justify-between gap-3 border-b border-line px-5 py-3.5">
            <slot name="header"><h2 :id="titleId" class="truncate text-[15px] font-semibold">{{ title }}</h2></slot>
            <button v-if="dismissible" type="button" class="icon-btn -mr-1.5" :aria-label="t('common.close')" @click="emit('close')"><X class="size-4" /></button>
          </header>
          <div class="min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-5 py-4"><slot /></div>
          <footer v-if="$slots.footer" class="flex flex-wrap items-center justify-end gap-2 border-t border-line px-5 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
            <slot name="footer" />
          </footer>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
