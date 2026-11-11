<script setup>
import { ref, watch, onMounted } from 'vue'
import QRCode from 'qrcode'

const props = defineProps({ value: String, size: { type: Number, default: 200 }, label: String })
const src = ref('')
async function render() {
  if (!props.value) { src.value = ''; return }
  src.value = await QRCode.toDataURL(props.value, { width: props.size * 2, margin: 1, errorCorrectionLevel: 'M', color: { dark: '#09090b', light: '#ffffff' } })
}
onMounted(render)
watch(() => props.value, render)
</script>

<template>
  <img v-if="src" :src="src" :alt="label" :width="size" :height="size" class="rounded-lg border border-line bg-white p-1.5" />
</template>
