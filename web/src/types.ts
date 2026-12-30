export interface Group {
  id: number
  name: string
  createdAt: string
}

export interface Proxy {
  name: string
  type: string
  status: string
  err?: string
  localAddr?: string
  remoteAddr?: string
  plugin?: string
}

export type InstanceStatus = 'running' | 'starting' | 'stopped' | 'error'

export interface RuntimeState {
  status: InstanceStatus
  pid?: number
  startedAt?: string
  lastError?: string
  proxies: Proxy[]
}

export interface Instance extends RuntimeState {
  id: string
  name: string
  groupId: number
  autostart: boolean
  createdAt: string
  updatedAt: string
}

export interface Settings {
  logRetentionDays: number
  logMaxSizeMB: number
}

export interface BinaryInfo {
  path: string
  version: string
  installed: boolean
  size: number
}

export interface LogLine {
  time: string
  level: string
  msg: string
  raw: string
}

export interface LogFile {
  name: string
  size: number
  modTime: string
}
