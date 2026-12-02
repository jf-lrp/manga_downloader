// Mirrors the event payloads in internal/job and app.go. Wails only generates
// types for bound method signatures, so these are kept by hand.

export type EventKind = 'discovering' | 'saved' | 'skipped' | 'failed' | 'converted'

export type FolderMode = 'nested' | 'series' | 'none'

export interface RowStatus {
  state: 'pending' | 'reading' | 'downloading' | 'done' | 'failed'
  done: number
  total: number
  saved: number
  error?: string
}

export interface JobEvent {
  kind: EventKind
  link: number
  links: number
  done: number
  total: number
  url: string
  dir?: string
  file?: string
  previous?: string
  reason?: string
}

export interface Problem {
  url: string
  reason: string
}

export interface JobResult {
  found: number
  saved: string[] | null
  skipped: Problem[] | null
  failed: Problem[] | null
  failedPages?: string[] | null
  outputDirs?: string[] | null
  archives?: string[] | null
  unmeasured: number
  notConverted: Problem[] | null
}

export interface JobDone {
  result: JobResult
  cancelled: boolean
  error?: string
}
