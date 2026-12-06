<template>
  <Teleport to="body">
    <div v-if="modalOpen" class="ui-modal-backdrop" @click.self="closeImportModal">
      <div class="ui-modal" role="dialog" aria-modal="true" aria-labelledby="ui-modal-title">
        <div class="ui-modal-header">
          <h2 id="ui-modal-title">URL からインポート</h2>
          <button type="button" class="ui-btn-icon" aria-label="閉じる" @click="closeImportModal">×</button>
        </div>

        <form class="ui-modal-body" @submit.prevent="onSubmit">
          <div class="ui-field">
            <label for="ui-space-select">保存先スペース</label>
            <select id="ui-space-select" v-model="selectedSpaceId" required>
              <option v-for="space in availableSpaces" :key="space.id" :value="space.id">
                {{ space.name || space.id }}
              </option>
            </select>
          </div>

          <div class="ui-field">
            <label for="ui-target-path">保存先フォルダパス</label>
            <input
              id="ui-target-path"
              v-model.trim="targetPathInput"
              type="text"
              placeholder="/ (例: /Inbox)"
            />
          </div>

          <div class="ui-field">
            <label for="ui-source-url">取得元 URL (http / https)</label>
            <input
              id="ui-source-url"
              v-model.trim="urlInput"
              type="url"
              required
              placeholder="https://example.com/archive.tar.gz"
            />
          </div>

          <div class="ui-field">
            <label for="ui-filename">保存ファイル名（任意）</label>
            <input
              id="ui-filename"
              v-model.trim="filenameInput"
              type="text"
              placeholder="空欄の場合は URL または Content-Disposition から自動決定"
            />
          </div>

          <p v-if="errorMsg" class="ui-error">{{ errorMsg }}</p>

          <div class="ui-modal-footer">
            <button type="button" class="ui-btn ui-btn-secondary" @click="closeImportModal">
              キャンセル
            </button>
            <button type="submit" class="ui-btn ui-btn-primary" :disabled="submitting || !selectedSpaceId">
              {{ submitting ? '投入中...' : 'インポート開始' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useSpacesStore } from '@opencloud-eu/web-pkg'
import { useUrlImporter } from '../composables/useUrlImporter'

const { modalOpen, modalTarget, closeImportModal, submitJob } = useUrlImporter()
const spacesStore = useSpacesStore()

const availableSpaces = computed(() => spacesStore.spaces ?? [])
const selectedSpaceId = ref('')
const targetPathInput = ref('/')
const urlInput = ref('')
const filenameInput = ref('')
const submitting = ref(false)
const errorMsg = ref('')

watch(modalOpen, (open) => {
  if (open) {
    errorMsg.value = ''
    selectedSpaceId.value =
      modalTarget.value.spaceId || spacesStore.personalSpace?.id || availableSpaces.value[0]?.id || ''
    targetPathInput.value = modalTarget.value.targetPath || '/'
  }
})

async function onSubmit() {
  if (!urlInput.value || !selectedSpaceId.value) return
  submitting.value = true
  errorMsg.value = ''
  try {
    const normalizedPath = targetPathInput.value.startsWith('/')
      ? targetPathInput.value
      : `/${targetPathInput.value}`
    await submitJob({
      url: urlInput.value,
      spaceId: selectedSpaceId.value,
      targetPath: normalizedPath || '/',
      filename: filenameInput.value || undefined
    })
    urlInput.value = ''
    filenameInput.value = ''
    closeImportModal()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : 'ジョブの投入に失敗しました'
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.ui-modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.55);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 9999;
}
.ui-modal {
  width: min(520px, 92vw);
  background: var(--oc-role-surface, #ffffff);
  color: var(--oc-role-on-surface, #0f172a);
  border: 1px solid var(--oc-role-outline-variant, #cbd5e1);
  border-radius: 8px;
  box-shadow: 0 20px 40px rgba(0, 0, 0, 0.3);
  overflow: hidden;
}
.ui-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--oc-role-outline-variant, #e2e8f0);
}
.ui-modal-header h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-btn-icon {
  border: none;
  background: transparent;
  font-size: 20px;
  cursor: pointer;
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-modal-body {
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.ui-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.ui-field label {
  font-size: 13px;
  font-weight: 500;
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-field input,
.ui-field select {
  padding: 8px 10px;
  border: 1px solid var(--oc-role-outline, #cbd5e1);
  border-radius: 6px;
  font-size: 14px;
  background: var(--oc-role-surface, #ffffff);
  color: var(--oc-role-on-surface, #0f172a);
}
.ui-error {
  margin: 0;
  color: #dc2626;
  font-size: 13px;
}
.ui-modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 4px;
}
.ui-btn {
  padding: 8px 14px;
  border-radius: 6px;
  border: 1px solid transparent;
  font-size: 13px;
  font-weight: 500;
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
.ui-btn-primary:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
