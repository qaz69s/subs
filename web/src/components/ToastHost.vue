<script setup>
import { CircleCheck, CircleAlert, Info, X } from 'lucide-vue-next'
import { toasts, dismiss } from '../composables/toast'
import { t } from '../i18n'
const icons = { success: CircleCheck, error: CircleAlert, info: Info }
const colors = { success: 'text-ok', error: 'text-bad', info: 'text-accent-text' }
</script>

<template>
  <div class="pointer-events-none fixed inset-x-0 top-0 z-[60] flex flex-col items-center gap-2 p-3 sm:items-end sm:p-4" aria-live="polite" role="status">
    <TransitionGroup enter-active-class="transition duration-200 ease-out" enter-from-class="opacity-0 -translate-y-2" leave-active-class="transition duration-150 ease-in" leave-to-class="opacity-0">
      <div v-for="x in toasts" :key="x.id" class="pointer-events-auto flex w-full max-w-sm items-start gap-2.5 rounded-xl border border-line bg-surface px-3.5 py-3 text-sm" style="box-shadow: var(--shadow-lg)">
        <component :is="icons[x.type]" class="mt-0.5 size-4 shrink-0" :class="colors[x.type]" aria-hidden="true" />
        <p class="min-w-0 flex-1 break-words text-fg">{{ x.message }}</p>
        <button type="button" class="-m-1 rounded p-1 text-subtle hover:text-fg" :aria-label="t('common.close')" @click="dismiss(x.id)"><X class="size-3.5" /></button>
      </div>
    </TransitionGroup>
  </div>
</template>
