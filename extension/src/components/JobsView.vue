<template>
  <div class="ui-jobs-page">
    <div class="ui-jobs-header">
      <div>
        <h1>URL Importer</h1>
        <p class="ui-subtitle">外部 URL からのサーバー間転送ジョブ一覧・再開・履歴管理</p>
      </div>
      <div class="ui-header-actions">
        <button type="button" class="ui-btn ui-btn-secondary" :disabled="loading" @click="fetchJobs">
          更新
        </button>
        <button type="button" class="ui-btn ui-btn-primary" @click="openDefaultModal">
          URL からインポート
        </button>
      </div>
    </div>

    <div v-if="jobs.length === 0" class="ui-empty">
      インポートジョブはまだありません。
    </div>

    <div v-else class="ui-jobs-list">
      <div v-for="job in jobs" :key="job.id" class="ui-job-card">
        <div class="ui-job-top">
          <div class="ui-job-title">
            <strong class="ui-job-name">{{ job.filename }}</strong>
            <span class="ui-badge" :class="`status-${job.status}`">{{ jobStatusLabel(job.status) }}</span>
          </div>
          <div class="ui-job-actions">
            <button
              v-if="job.status === 'paused_expired' || job.status === 'failed'"
              type="button"
              class="ui-btn ui-btn-primary"
              @click="resumeJob(job.id)"
            >
              再開
            </button>
            <button
              type="button"
              class="ui-btn ui-btn-secondary"
              @click="cancelOrDeleteJob(job.id)"
            >
              {{ isActiveStatus(job.status) ? 'キャンセル' : '削除' }}
            </button>
          </div>
        </div>

        <div class="ui-job-url">{{ maskUrlCredentials(job.url) }}</div>
        <div class="ui-job-dest">保存先: {{ spaceLabel(job.spaceId) }} {{ job.targetPath || '/' }}</div>

        <div class="ui-progress-row">
          <div class="ui-progress-track">
            <div
              class="ui-progress-fill"
              :class="{ 'is-indeterminate': job.status === 'spooling' || (isActiveStatus(job.status) && job.totalBytes <= 0) }"
              :style="progressStyle(job)"
            />
          </div>
          <span class="ui-bytes">
            {{ formatBytes(job.bytesTransferred) }}
            <template v-if="job.totalBytes > 0"> / {{ formatBytes(job.totalBytes) }}</template>
          </span>
        </div>

        <p v-if="job.errorMessage" class="ui-error">{{ job.errorMessage }}</p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useSpacesStore } from '@opencloud-eu/web-pkg'
import {
  formatBytes,
  isActiveStatus,
  jobStatusLabel,
  maskUrlCredentials,
  useUrlImporter
} from '../composables/useUrlImporter'
import type { ImportJob } from '../types'

const { jobs, loading, fetchJobs, resumeJob, cancelOrDeleteJob, openImportModal, connectSSE } =
  useUrlImporter()
const spacesStore = useSpacesStore()

function spaceLabel(spaceId: string): string {
  return spacesStore.spaces?.find((s) => s.id === spaceId)?.name || spaceId
}

function openDefaultModal() {
  const personal = spacesStore.personalSpace
  openImportModal({
    spaceId: personal?.id || '',
    targetPath: '/',
    spaceName: personal?.name || 'Personal'
  })
}

function progressStyle(job: ImportJob): Record<string, string> {
  if (job.status === 'completed') return { width: '100%' }
  if (job.totalBytes > 0 && job.status === 'uploading') {
    const pct = Math.min(100, Math.round((job.bytesTransferred / job.totalBytes) * 100))
    return { width: `${pct}%` }
  }
  return {}
}

onMounted(() => {
  void fetchJobs()
  void connectSSE()
})
</script>

<style scoped>
.ui-jobs-page {
  max-width: 920px;
  margin: 0 auto;
  padding: 24px 20px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-jobs-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.ui-jobs-header h1 {
  margin: 0;
  font-size: 22px;
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-subtitle {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--oc-role-on-surface-variant, #64748b);
}
.ui-header-actions {
  display: flex;
  gap: 8px;
}
.ui-empty {
  padding: 32px;
  text-align: center;
  border: 1px dashed var(--oc-role-outline, #cbd5e1);
  border-radius: 8px;
  color: var(--oc-role-on-surface-variant, #64748b);
}
.ui-jobs-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.ui-job-card {
  padding: 14px 16px;
  border-radius: 8px;
  border: 1px solid var(--oc-role-outline-variant, #e2e8f0);
  background: var(--oc-role-surface, #ffffff);
  color: var(--oc-role-on-surface, #0f172a);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.ui-job-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.ui-job-title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1 1 0%;
  min-width: 0;
  overflow: hidden;
}
.ui-job-name {
  color: var(--oc-role-on-surface, #0f172a);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ui-job-actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}
.ui-badge {
  font-size: 12px;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--oc-role-secondary-container, #e2e8f0);
  color: var(--oc-role-on-secondary-container, #0f172a);
  white-space: nowrap;
}
.ui-badge.status-completed {
  background: #dcfce7;
  color: #166534;
}
.ui-badge.status-failed {
  background: #fee2e2;
  color: #991b1b;
}
.ui-badge.status-paused_expired {
  background: #fef3c7;
  color: #92400e;
}
.ui-badge.status-spooling,
.ui-badge.status-uploading {
  background: #dbeafe;
  color: #1e40af;
}
.ui-job-url,
.ui-job-dest {
  font-size: 12px;
  color: var(--oc-role-on-surface-variant, #64748b);
  word-break: break-all;
}
.ui-progress-row {
  display: flex;
  align-items: center;
  gap: 10px;
}
.ui-progress-track {
  flex: 1;
  height: 6px;
  background: var(--oc-role-outline-variant, #e2e8f0);
  border-radius: 999px;
  overflow: hidden;
}
.ui-progress-fill {
  height: 100%;
  background: var(--oc-role-primary, #2563eb);
  transition: width 0.25s ease;
}
.ui-progress-fill.is-indeterminate {
  width: 35%;
  animation: ui-slide 1.2s infinite ease-in-out;
}
.ui-bytes {
  font-size: 12px;
  color: var(--oc-role-on-surface-variant, #475569);
  min-width: 110px;
  text-align: right;
}
.ui-error {
  margin: 0;
  font-size: 12px;
  color: #dc2626;
}
.ui-btn {
  padding: 6px 12px;
  border-radius: 6px;
  border: 1px solid transparent;
  font-size: 13px;
  cursor: pointer;
}
.ui-btn-secondary {
  background: transparent;
  border-color: var(--oc-role-outline, #cbd5e1);
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-btn-primary {
  background: var(--oc-role-primary, #2563eb);
  color: var(--oc-role-on-primary, #ffffff);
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
