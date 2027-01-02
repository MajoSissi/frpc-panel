import type {
  BinaryInfo,
  Group,
  Instance,
  LogFile,
  LogLine,
  Settings,
} from './types'

export class ApiError extends Error {
  status: number
  line?: number
  constructor(message: string, status: number, line?: number) {
    super(message)
    this.status = status
    this.line = line
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, {
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  })
  if (!res.ok) {
    let message = `请求失败 (${res.status})`
    let line: number | undefined
    try {
      const data = await res.json()
      if (data?.error) message = data.error
      if (typeof data?.line === 'number' && data.line > 0) line = data.line
    } catch {
      /* ignore */
    }
    throw new ApiError(message, res.status, line)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const api = {
  // 分组
  listGroups: () => request<Group[]>('/groups'),
  createGroup: (name: string) =>
    request<Group>('/groups', { method: 'POST', body: JSON.stringify({ name }) }),
  updateGroup: (id: number, name: string) =>
    request<Group>(`/groups/${id}`, { method: 'PUT', body: JSON.stringify({ name }) }),
  deleteGroup: (id: number) => request<void>(`/groups/${id}`, { method: 'DELETE' }),

  // 实例
  listInstances: () => request<Instance[]>('/instances'),
  getInstance: (id: string) => request<Instance>(`/instances/${id}`),
  createInstance: (payload: { name: string; groupId: number; autostart?: boolean; config?: string }) =>
    request<Instance>('/instances', { method: 'POST', body: JSON.stringify(payload) }),
  updateInstance: (id: string, payload: { name: string; groupId: number; autostart?: boolean }) =>
    request<Instance>(`/instances/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteInstance: (id: string) => request<void>(`/instances/${id}`, { method: 'DELETE' }),
  getConfig: (id: string) =>
    request<{ config: string; format?: string; raw?: string }>(`/instances/${id}/config`),
  putConfig: (id: string, config: string, format?: string, raw?: string) =>
    request<{ config: string }>(`/instances/${id}/config`, {
      method: 'PUT',
      body: JSON.stringify({ config, format, raw }),
    }),
  setLogLevel: (id: string, content: string, format: string, level: string, save = true) =>
    request<{ config: string; raw: string; format: string; level: string }>(
      `/instances/${id}/log-level`,
      { method: 'POST', body: JSON.stringify({ content, format, level, save }) },
    ),
  convertConfig: (id: string, from: string, to: string, content: string) =>
    request<{ config: string; format: string }>(`/instances/${id}/convert`, {
      method: 'POST',
      body: JSON.stringify({ format: from, to, content }),
    }),
  startInstance: (id: string) =>
    request<Instance>(`/instances/${id}/start`, { method: 'POST' }),
  stopInstance: (id: string) =>
    request<Instance>(`/instances/${id}/stop`, { method: 'POST' }),
  restartInstance: (id: string) =>
    request<Instance>(`/instances/${id}/restart`, { method: 'POST' }),

  // 日志
  getLogs: (id: string, params: { level?: string; keyword?: string; limit?: number; file?: string }) => {
    const q = new URLSearchParams()
    if (params.level) q.set('level', params.level)
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.limit) q.set('limit', String(params.limit))
    if (params.file) q.set('file', params.file)
    return request<{ lines: LogLine[]; size: number }>(`/instances/${id}/logs?${q.toString()}`)
  },
  listLogFiles: (id: string) => request<LogFile[]>(`/instances/${id}/logs/files`),
  cleanLogs: (id: string) => request<void>(`/instances/${id}/logs`, { method: 'DELETE' }),
  exportLogsUrl: (id: string, params: { level?: string; keyword?: string; file?: string }) => {
    const q = new URLSearchParams()
    if (params.level) q.set('level', params.level)
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.file) q.set('file', params.file)
    return `/api/instances/${id}/logs/export?${q.toString()}`
  },

  // 二进制
  getBinary: () => request<BinaryInfo>('/binary'),

  // 设置
  getSettings: () => request<Settings>('/settings'),
  putSettings: (settings: Settings) =>
    request<Settings>('/settings', { method: 'PUT', body: JSON.stringify(settings) }),

  // 模板
  getTemplate: () => request<{ config: string }>('/templates/frpc'),
}
