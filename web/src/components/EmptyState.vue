<script setup>
defineProps({ title: String, hint: String, variant: { type: String, default: 'box' } })
</script>

<template>
  <div class="flex flex-col items-center px-6 py-14 text-center">
    <!-- Minimal line illustration (inline SVG, follows theme colours) -->
    <svg v-if="variant === 'box'" class="mb-5 h-24 w-32" viewBox="0 0 128 96" fill="none" aria-hidden="true">
      <rect x="20" y="28" width="88" height="56" rx="10" fill="var(--surface-2)" stroke="var(--line-strong)" />
      <path d="M20 44h88" stroke="var(--line-strong)" />
      <rect x="32" y="54" width="40" height="6" rx="3" fill="var(--line-strong)" />
      <rect x="32" y="66" width="26" height="6" rx="3" fill="var(--line)" />
      <circle cx="96" cy="22" r="14" fill="var(--accent-soft)" stroke="var(--accent)" stroke-opacity=".5" />
      <path d="M96 16v12M90 22h12" stroke="var(--accent)" stroke-width="2" stroke-linecap="round" />
    </svg>
    <svg v-else-if="variant === 'search'" class="mb-5 h-24 w-32" viewBox="0 0 128 96" fill="none" aria-hidden="true">
      <rect x="18" y="20" width="70" height="56" rx="10" fill="var(--surface-2)" stroke="var(--line-strong)" />
      <rect x="30" y="34" width="36" height="6" rx="3" fill="var(--line-strong)" />
      <rect x="30" y="46" width="24" height="6" rx="3" fill="var(--line)" />
      <circle cx="86" cy="58" r="16" fill="var(--surface)" stroke="var(--accent)" stroke-width="2" />
      <path d="m98 70 10 10" stroke="var(--accent)" stroke-width="3" stroke-linecap="round" />
    </svg>
    <svg v-else class="mb-5 h-24 w-32" viewBox="0 0 128 96" fill="none" aria-hidden="true">
      <path d="M34 70a18 18 0 0 1 2-36 26 26 0 0 1 50-4 20 20 0 0 1 8 40Z" fill="var(--surface-2)" stroke="var(--line-strong)" />
      <path d="M64 46v22m-9-9 9 9 9-9" stroke="var(--accent)" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
    <h3 class="text-[15px] font-semibold text-fg">{{ title }}</h3>
    <p v-if="hint" class="mt-1.5 max-w-sm text-sm text-muted">{{ hint }}</p>
    <div v-if="$slots.default" class="mt-5 flex flex-wrap justify-center gap-2"><slot /></div>
  </div>
</template>
