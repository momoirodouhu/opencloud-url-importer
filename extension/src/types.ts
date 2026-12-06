export type JobStatus =
  | 'queued'
  | 'spooling'
  | 'uploading'
  | 'paused_expired'
  | 'completed'
  | 'failed'
  | 'canceled'

export interface ImportJob {
  id: string
  userId: string
  url: string
  spaceId: string
  targetPath: string
  filename: string
  status: JobStatus
  bytesTransferred: number
  totalBytes: number
  tusLocation?: string
  errorMessage?: string
  createdAt: string
  updatedAt: string
}

export interface SubmitJobInput {
  url: string
  spaceId: string
  targetPath: string
  filename?: string
}

export interface ImportTarget {
  spaceId: string
  targetPath: string
  spaceName?: string
}
