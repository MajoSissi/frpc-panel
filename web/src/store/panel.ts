import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { api } from '../api'
import type { Group, Instance } from '../types'

export const usePanelStore = defineStore('panel', () => {
  const groups = ref<Group[]>([])
  const instances = ref<Instance[]>([])
  const loading = ref(false)
  const toast = ref<{ text: string; kind: 'info' | 'error' | 'success' } | null>(null)
  let toastTimer: number | undefined

  function notify(text: string, kind: 'info' | 'error' | 'success' = 'info') {
    toast.value = { text, kind }
    window.clearTimeout(toastTimer)
    toastTimer = window.setTimeout(() => (toast.value = null), 3600)
  }

  async function fetchGroups() {
    groups.value = await api.listGroups()
  }

  async function fetchInstances() {
    instances.value = await api.listInstances()
  }

  async function refresh() {
    loading.value = true
    try {
      await Promise.all([fetchGroups(), fetchInstances()])
    } finally {
      loading.value = false
    }
  }

  async function pollInstances() {
    try {
      instances.value = await api.listInstances()
    } catch {
      /* 静默 */
    }
  }

  async function createGroup(name: string) {
    const g = await api.createGroup(name)
    groups.value.push(g)
    return g
  }

  async function updateGroup(id: number, name: string) {
    const g = await api.updateGroup(id, name)
    const idx = groups.value.findIndex((x) => x.id === id)
    if (idx >= 0) groups.value[idx] = g
    return g
  }

  async function deleteGroup(id: number) {
    await api.deleteGroup(id)
    groups.value = groups.value.filter((g) => g.id !== id)
    for (const inst of instances.value) {
      if (inst.groupId === id) inst.groupId = 0
    }
  }

  const groupName = computed(() => (id: number) => {
    if (!id) return '未分类'
    return groups.value.find((g) => g.id === id)?.name ?? '未知分组'
  })

  return {
    groups,
    instances,
    loading,
    toast,
    notify,
    fetchGroups,
    fetchInstances,
    refresh,
    pollInstances,
    createGroup,
    updateGroup,
    deleteGroup,
    groupName,
  }
})
