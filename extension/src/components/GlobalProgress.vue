<template>
  <div>
    <ImportModal />
    <div v-if="visibleJobs.length > 0" class="ui-global-bar">
      <div class="ui-global-summary">
        <span class="ui-global-title">
          URL インポート: 進行中 {{ activeJobs.length }} 件
          <template v-if="pausedJobs.length > 0"> / 要再開 {{ pausedJobs.length }} 件</template>
        </span>
        <router-link to="/url-importer" class="ui-global-link">詳細を開く</router-link>
      </div>

      <div v-for="job in visibleJobs.slice(0, 2)" :key="job.id" class="ui-global-item">
        <div class="ui-global-meta">
          <span class="ui-filename">{{ job.filename }}</span>
          <span class="ui-phase">{{ jobStatusLabel(job.status) }}</span>
          <span class="ui-bytes">
            {{ formatBytes(job.bytesTransferred) }}
            <template v-if="job.totalBytes > 0"> / {{ formatBytes(job.totalBytes) }}</template>
          </span>
        </div>
        <div class="ui-progress-track">
          <div
            class="ui-progress-fill"
            :class="{ 'is-indeterminate': job.totalBytes <= 0 || job.status === 'spooling' }"
            :style="progressStyle(job)"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import ImportModal from './ImportModal.vue'
import { formatBytes, jobStatusLabel, useUrlImporter } from '../composables/useUrlImporter'
import type { ImportJob } from '../types'

const { activeJobs, pausedJobs, connectSSE, disconnectSSE } = useUrlImporter()

const visibleJobs = computed(() => [...activeJobs.value, ...pausedJobs.value])

function progressStyle(job: ImportJob): Record<string, string> {
  if (job.totalBytes > 0 && job.status === 'uploading') {
    const pct = Math.min(100, Math.round((job.bytesTransferred / job.totalBytes) * 100))
    return { width: `${pct}%` }
  }
  return {}
}

onMounted(() => {
  void connectSSE()
})

onUnmounted(() => {
  disconnectSSE()
})
</script>

<style scoped>
.ui-global-bar {
  margin: 8px 12px;
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--oc-color-background-default, #ffffff);
  border: 1px solid var(--oc-color-border, #e2e8f0);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.06);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.ui-global-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  font-weight: 600;
}
.ui-global-link {
  font-size: 12px;
  color: #2563eb;
  text-decoration: none;
}
.ui-global-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.ui-global-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.ui-filename {
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 240px;
}
.ui-phase {
  padding: 1px 6px;
  border-radius: 4px;
  background: #eff6ff;
  color: #1d4ed8;
}
.ui-bytes {
  margin-left: auto;
  color: #64748b;
}
.ui-progress-track {
  height: 6px;
  background: #e2e8f0;
  border-radius: 999px;
  overflow: hidden;
}
.ui-progress-fill {
  height: 100%;
  background: #2563eb;
  transition: width 0.25s ease;
}
.ui-progress-fill.is-indeterminate {
  width: 35%;
  animation: ui-slide 1.2s infinite ease-in-out;
}
@keyframes ui-slide {
  0% {
    transform: translateX(-100%);
  }
  100% {
    transform: translateX(300%);
  }
}
</style>
