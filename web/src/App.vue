<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import AppLayout from './components/AppLayout.vue'
import ToastHost from './components/ToastHost.vue'
import ConfirmHost from './components/ConfirmHost.vue'

const route = useRoute()
const bare = computed(() => route.meta.public)
</script>

<template>
  <RouterView v-if="bare" />
  <AppLayout v-else>
    <RouterView v-slot="{ Component, route: r }">
      <Transition name="page" mode="out-in">
        <div :key="r.path"><component :is="Component" /></div>
      </Transition>
    </RouterView>
  </AppLayout>
  <ToastHost />
  <ConfirmHost />
</template>
