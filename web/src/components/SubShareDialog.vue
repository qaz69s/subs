<script setup>
import { computed } from 'vue'
import { Copy, ExternalLink, Info, TriangleAlert } from 'lucide-vue-next'
import Modal from './Modal.vue'
import QrCode from './QrCode.vue'
import { t } from '../i18n'
import { copyText } from '../composables/format'
import { subLinks } from '../composables/subLinks'

const props = defineProps({ sub: Object })
const emit = defineEmits(['close'])
const links = computed(() => subLinks(props.sub))
const inputId = 'share-url'
</script>

<template>
  <Modal :open="!!sub" :title="t('subs.shareTitle')" size="md" @close="emit('close')">
    <div v-if="sub && !links.url" class="flex items-start gap-2 rounded-lg bg-warn-soft px-3 py-2.5 text-sm text-warn" role="alert">
      <TriangleAlert class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <span>{{ t('subs.noBaseUrl') }} <RouterLink to="/settings" class="font-medium underline" @click="emit('close')">{{ t('dashboard.goSettings') }}</RouterLink></span>
    </div>
    <div v-else-if="sub" class="space-y-5">
      <div class="flex flex-col items-center gap-2">
        <QrCode :value="links.url" :size="196" :label="t('subs.qr')" />
        <p class="text-center text-xs text-muted">{{ t('subs.qrHint') }}</p>
      </div>
      <div>
        <label class="label" :for="inputId">{{ t('subs.linkAuto') }}</label>
        <div class="flex gap-2">
          <input :id="inputId" :value="links.url" readonly class="input mono min-w-0 flex-1 text-[12px]" @focus="$event.target.select()" />
          <button type="button" class="btn shrink-0" :aria-label="t('subs.copyLink')" @click="copyText(links.url)"><Copy class="size-4" aria-hidden="true" /><span class="max-sm:sr-only">{{ t('common.copy') }}</span></button>
        </div>
      </div>
      <div class="grid grid-cols-2 gap-2">
        <a :href="links.clashDeep" class="btn btn-primary"><ExternalLink class="size-4" aria-hidden="true" />{{ t('subs.importClash') }}</a>
      </div>
      <p class="flex items-start gap-2 rounded-lg bg-surface-2 px-3 py-2.5 text-[13px] text-muted">
        <Info class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        <span>{{ t('subs.autoHint') }}</span>
      </p>
    </div>
  </Modal>
</template>
