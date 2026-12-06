import { computed, ref } from 'vue'
import { useAuthStore, useMessages } from '@opencloud-eu/web-pkg'
import type { ImportJob, ImportTarget, SubmitJobInput } from '../types'

const API_BASE = '/api/url-importer'

const jobs = ref<ImportJob[]>([])
const loading = ref(false)
const sseConnected = ref(false)
const modalOpen = ref(false)
const modalTarget = ref<ImportTarget>({ spaceId: '', targetPath: '/' })

let sseController: AbortController | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | null = null

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '不明'
  if (bytes === 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / Math.pow(1024, i)
  return `${val >= 10 || i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`
}

export function jobStatusLabel(status: ImportJob['status']): string {
  switch (status) {
    case 'queued':
      return '待機中'
    case 'spooling':
      return 'ダウンロード中'
    case 'uploading':
      return 'OpenCloud へ転送中'
    case 'paused_expired':
      return '期限切れ停止'
    case 'completed':
      return '完了'
    case 'failed':
      return '失敗'
    case 'canceled':
      return 'キャンセル'
  }
}

export function isActiveStatus(status: ImportJob['status']): boolean {
  return status === 'queued' || status === 'spooling' || status === 'uploading'
}

export function maskUrlCredentials(rawUrl: string): string {
  return rawUrl.replace(/^(https?:\/\/[^/:@\s]+):([^/@\s]+)@/i, '$1:****@')
}

function getToken(): string {
  const authStore = useAuthStore()
  return authStore.accessToken || ''
}

function notify(title: string, desc: string, status: 'success' | 'warning' | 'danger') {
  try {
    const messages = useMessages()
    const timeout = status === 'success' ? 5 : 15
    messages.showMessage({ title, desc, status, timeout })
  } catch {
    // Ignore if messages store is unavailable outside app runtime.
  }
}

function upsertJob(incoming: ImportJob) {
  const idx = jobs.value.findIndex((j) => j.id === incoming.id)
  const prevStatus = idx >= 0 ? jobs.value[idx].status : undefined

  if (idx >= 0) {
    jobs.value[idx] = incoming
  } else {
    jobs.value.unshift(incoming)
  }

  if (prevStatus && prevStatus !== incoming.status) {
    if (incoming.status === 'completed') {
      notify('URL インポート完了', `${incoming.filename} を保存しました`, 'success')
    } else if (incoming.status === 'paused_expired') {
      notify('URL インポート一時停止', `${incoming.filename}: セッション期限切れのため再開が必要です`, 'warning')
    } else if (incoming.status === 'failed') {
      notify('URL インポート失敗', `${incoming.filename}: ${incoming.errorMessage || 'エラー'}`, 'danger')
    }
  }
}

async function authFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const token = getToken()
  if (!token) {
    throw new Error('認証トークンが取得できません')
  }
  const headers = new Headers(init.headers)
  headers.set('Authorization', `Bearer ${token}`)
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  return fetch(`${API_BASE}${path}`, { ...init, headers })
}

async function parseError(resp: Response): Promise<string> {
  try {
    const data = await resp.json()
    if (data?.error) return String(data.error)
  } catch {
    // ignore parse error
  }
  return `HTTP ${resp.status}`
}

export function useUrlImporter() {
  const activeJobs = computed(() => jobs.value.filter((j) => isActiveStatus(j.status)))
  const pausedJobs = computed(() => jobs.value.filter((j) => j.status === 'paused_expired'))

  function openImportModal(target: ImportTarget) {
    modalTarget.value = {
      spaceId: target.spaceId,
      targetPath: target.targetPath || '/',
      spaceName: target.spaceName
    }
    modalOpen.value = true
  }

  function closeImportModal() {
    modalOpen.value = false
  }

  async function fetchJobs(): Promise<void> {
    loading.value = true
    try {
      const resp = await authFetch('/jobs')
      if (!resp.ok) throw new Error(await parseError(resp))
      const data = (await resp.json()) as { jobs?: ImportJob[] }
      jobs.value = data.jobs ?? []
    } finally {
      loading.value = false
    }
  }

  async function submitJob(input: SubmitJobInput): Promise<ImportJob> {
    const resp = await authFetch('/jobs', {
      method: 'POST',
      body: JSON.stringify(input)
    })
    if (!resp.ok) throw new Error(await parseError(resp))
    const job = (await resp.json()) as ImportJob
    upsertJob(job)
    return job
  }

  async function resumeJob(id: string): Promise<ImportJob> {
    const resp = await authFetch(`/jobs/${encodeURIComponent(id)}/resume`, {
      method: 'POST'
    })
    if (!resp.ok) throw new Error(await parseError(resp))
    const job = (await resp.json()) as ImportJob
    upsertJob(job)
    return job
  }

  async function cancelOrDeleteJob(id: string): Promise<void> {
    const resp = await authFetch(`/jobs/${encodeURIComponent(id)}`, {
      method: 'DELETE'
    })
    if (!resp.ok) throw new Error(await parseError(resp))
    const data = (await resp.json()) as { status?: string }
    if (data.status === 'deleted') {
      jobs.value = jobs.value.filter((j) => j.id !== id)
    } else {
      await fetchJobs()
    }
  }

  function disconnectSSE() {
    if (reconnectTimer) {
      clearTimeout(reconnectTimer)
      reconnectTimer = null
    }
    if (sseController) {
      sseController.abort()
      sseController = null
    }
    sseConnected.value = false
  }

  async function connectSSE() {
    if (sseController) return
    const token = getToken()
    if (!token) return

    sseController = new AbortController()
    const signal = sseController.signal

    try {
      const resp = await fetch(`${API_BASE}/events`, {
        headers: {
          Authorization: `Bearer ${token}`,
          Accept: 'text/event-stream'
        },
        signal
      })

      if (!resp.ok || !resp.body) {
        throw new Error(`SSE HTTP ${resp.status}`)
      }

      sseConnected.value = true
      const reader = resp.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''

      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })

        let boundary: number
        while ((boundary = buffer.indexOf('\n\n')) !== -1) {
          const rawEvent = buffer.slice(0, boundary)
          buffer = buffer.slice(boundary + 2)
          handleSSEBlock(rawEvent)
        }
      }
    } catch (err) {
      if ((err as Error)?.name === 'AbortError') return
    } finally {
      sseConnected.value = false
      sseController = null
      if (!signal.aborted) {
        reconnectTimer = setTimeout(() => {
          reconnectTimer = null
          void connectSSE()
        }, 3000)
      }
    }
  }

  return {
    jobs,
    activeJobs,
    pausedJobs,
    loading,
    sseConnected,
    modalOpen,
    modalTarget,
    openImportModal,
    closeImportModal,
    fetchJobs,
    submitJob,
    resumeJob,
    cancelOrDeleteJob,
    connectSSE,
    disconnectSSE
  }
}

function handleSSEBlock(block: string) {
  let eventName = 'message'
  const dataLines: string[] = []

  for (const line of block.split('\n')) {
    if (line.startsWith(':')) continue
    if (line.startsWith('event:')) {
      eventName = line.slice(6).trim()
    } else if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).trim())
    }
  }

  if (dataLines.length === 0) return
  const payload = dataLines.join('\n')

  try {
    if (eventName === 'snapshot') {
      jobs.value = JSON.parse(payload) as ImportJob[]
    } else if (eventName === 'job_updated') {
      upsertJob(JSON.parse(payload) as ImportJob)
    }
  } catch {
    // Ignore malformed SSE JSON frames.
  }
}
