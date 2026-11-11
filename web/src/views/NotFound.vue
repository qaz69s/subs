<script setup>
import EmptyState from '../components/EmptyState.vue'
import { t } from '../i18n'
</script>

<template>
  <EmptyState variant="search" :title="t('errors.notFound')" :hint="t('errors.notFoundHint')">
    <RouterLink to="/" class="btn btn-primary">{{ t('errors.goHome') }}</RouterLink>
  </EmptyState>
</template>
