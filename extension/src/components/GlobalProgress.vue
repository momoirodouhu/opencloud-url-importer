<template>
  <ImportModal />
</template>

<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import ImportModal from './ImportModal.vue'
import { useUrlImporter } from '../composables/useUrlImporter'

const { connectSSE, disconnectSSE } = useUrlImporter()

onMounted(() => {
  void connectSSE()
})

onUnmounted(() => {
  disconnectSSE()
})
</script>
