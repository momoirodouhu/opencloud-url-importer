<template>
  <div class="ui-header-widget">
    <ImportModal />

    <button
      type="button"
      class="ui-header-btn"
      title="外部 URL から現在のフォルダへインポート"
      @click="openCurrentFolderModal"
    >
      <span class="ui-header-btn-icon">↓</span>
      <span class="ui-header-btn-label">URL インポート</span>
      <span v-if="activeJobs.length > 0" class="ui-header-badge">{{ activeJobs.length }}</span>
      <span v-else-if="pausedJobs.length > 0" class="ui-header-badge is-warn">{{ pausedJobs.length }}</span>
    </button>

    <div v-if="visibleJobs.length > 0" class="ui-header-popover">
      <div class="ui-global-summary">
        <span class="ui-global-title">
          進行中 {{ activeJobs.length }} 件
          <template v-if="pausedJobs.length > 0"> / 要再開 {{ pausedJobs.length }} 件</template>
        </span>
        <router-link to="/url-importer" class="ui-global-link">一覧</router-link>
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
import { useResourcesStore, useSpacesStore } from '@opencloud-eu/web-pkg'
import ImportModal from './ImportModal.vue'
import { formatBytes, jobStatusLabel, useUrlImporter } from '../composables/useUrlImporter'
import type { ImportJob } from '../types'

const { activeJobs, pausedJobs, openImportModal, connectSSE, disconnectSSE } = useUrlImporter()

const visibleJobs = computed(() => [...activeJobs.value, ...pausedJobs.value])

function openCurrentFolderModal() {
  const resourcesStore = useResourcesStore()
  const spacesStore = useSpacesStore()
  const currentFolder = resourcesStore.currentFolder
  const spaceId = spacesStore.currentSpace?.id || spacesStore.personalSpace?.id || ''
  const targetPath = currentFolder?.path || '/'
  const spaceName =
    spacesStore.currentSpace?.name || spacesStore.spaces.find((s) => s.id === spaceId)?.name

  openImportModal({
    spaceId,
    targetPath,
    spaceName
  })
}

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
.ui-header-widget {
  position: relative;
  display: inline-flex;
  align-items: center;
}
.ui-header-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border-radius: 6px;
  border: 1px solid var(--oc-color-border, #cbd5e1);
  background: var(--oc-color-background-default, #ffffff);
  color: var(--oc-color-text-default, #0f172a);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}
.ui-header-btn:hover {
  background: var(--oc-color-background-muted, #f1f5f9);
}
.ui-header-badge {
  padding: 1px 6px;
  border-radius: 999px;
  background: #2563eb;
  color: #ffffff;
  font-size: 11px;
  font-weight: 600;
}
.ui-header-badge.is-warn {
  background: #d97706;
}
.ui-header-popover {
  position: absolute;
  top: calc(100% + 8px);
  right: 0;
  width: 320px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--oc-color-background-default, #ffffff);
  color: var(--oc-color-text-default, #0f172a);
  border: 1px solid var(--oc-color-border, #e2e8f0);
  box-shadow: 0 10px 25px rgba(0, 0, 0, 0.12);
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 9000;
}
.ui-global-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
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
  gap: 6px;
  font-size: 11px;
}
.ui-filename {
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 140px;
}
.ui-phase {
  padding: 1px 5px;
  border-radius: 4px;
  background: #eff6ff;
  color: #1d4ed8;
}
.ui-bytes {
  margin-left: auto;
  color: #64748b;
}
.ui-progress-track {
  height: 5px;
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
