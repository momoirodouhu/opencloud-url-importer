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
            <label>保存先</label>
            <div class="ui-target-preview">
              {{ modalTarget.spaceName || modalTarget.spaceId || 'スペース未選択' }} :
              <code>{{ modalTarget.targetPath || '/' }}</code>
            </div>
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
            <button type="submit" class="ui-btn ui-btn-primary" :disabled="submitting || !modalTarget.spaceId">
              {{ submitting ? '投入中...' : 'インポート開始' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useUrlImporter } from '../composables/useUrlImporter'

const { modalOpen, modalTarget, closeImportModal, submitJob } = useUrlImporter()

const urlInput = ref('')
const filenameInput = ref('')
const submitting = ref(false)
const errorMsg = ref('')

watch(modalOpen, (open) => {
  if (open) {
    errorMsg.value = ''
  }
})

async function onSubmit() {
  if (!urlInput.value || !modalTarget.value.spaceId) return
  submitting.value = true
  errorMsg.value = ''
  try {
    await submitJob({
      url: urlInput.value,
      spaceId: modalTarget.value.spaceId,
      targetPath: modalTarget.value.targetPath,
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
  background: rgba(15, 23, 42, 0.5);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 9999;
}
.ui-modal {
  width: min(520px, 92vw);
  background: var(--oc-color-background-default, #ffffff);
  color: var(--oc-color-text-default, #0f172a);
  border-radius: 8px;
  box-shadow: 0 20px 40px rgba(0, 0, 0, 0.25);
  overflow: hidden;
}
.ui-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--oc-color-border, #e2e8f0);
}
.ui-modal-header h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}
.ui-btn-icon {
  border: none;
  background: transparent;
  font-size: 20px;
  cursor: pointer;
  color: inherit;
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
}
.ui-field input {
  padding: 8px 10px;
  border: 1px solid var(--oc-color-border, #cbd5e1);
  border-radius: 6px;
  font-size: 14px;
}
.ui-target-preview {
  font-size: 13px;
  padding: 8px 10px;
  background: var(--oc-color-background-muted, #f8fafc);
  border-radius: 6px;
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
  border-color: var(--oc-color-border, #cbd5e1);
  color: inherit;
}
.ui-btn-primary {
  background: #2563eb;
  color: #ffffff;
}
.ui-btn-primary:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
