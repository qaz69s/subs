<script setup>
import { TriangleAlert } from 'lucide-vue-next'
import Modal from './Modal.vue'
import { confirmState, settle } from '../composables/confirm'
import { t } from '../i18n'
</script>

<template>
  <Modal :open="confirmState.open" size="sm" @close="settle(false)">
    <div class="flex gap-3.5">
      <div v-if="confirmState.danger" class="flex size-9 shrink-0 items-center justify-center rounded-full bg-bad-soft text-bad"><TriangleAlert class="size-[18px]" aria-hidden="true" /></div>
      <div class="min-w-0">
        <h2 class="text-[15px] font-semibold">{{ confirmState.title || t('confirm.title') }}</h2>
        <p class="mt-1.5 break-words text-sm text-muted">{{ confirmState.message }}</p>
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn" @click="settle(false)">{{ t('confirm.cancel') }}</button>
      <button type="button" class="btn" :class="confirmState.danger ? 'btn-danger' : 'btn-primary'" autofocus @click="settle(true)">{{ confirmState.okText || t('confirm.ok') }}</button>
    </template>
  </Modal>
</template>
