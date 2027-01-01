<script setup lang="ts">
import { ref, onMounted, watch } from 'vue'
import { api } from '../api'
import { usePanelStore } from '../store/panel'
import type { BinaryInfo, Settings } from '../types'

const store = usePanelStore()
const settings = ref<Settings>({ logRetentionDays: 7, logMaxSizeMB: 5 })
const saving = ref(false)

const info = ref<BinaryInfo | null>(null)

let saveTimer: number | undefined
let ready = false

async function loadSettings() {
  try {
    settings.value = await api.getSettings()
    ready = true
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

async function loadBinary() {
  try {
    info.value = await api.getBinary()
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

async function save() {
  saving.value = true
  try {
    settings.value = await api.putSettings(settings.value)
  } catch (e) {
    store.notify((e as Error).message, 'error')
  } finally {
    saving.value = false
  }
}

function scheduleSave() {
  if (!ready) return
  window.clearTimeout(saveTimer)
  saveTimer = window.setTimeout(() => {
    save()
  }, 400)
}

watch(
  () => [settings.value.logRetentionDays, settings.value.logMaxSizeMB],
  () => scheduleSave(),
)

function onRetentionInput(v: string) {
  const n = Number(v)
  if (!Number.isFinite(n) || n <= 0) return
  settings.value.logRetentionDays = Math.min(3650, Math.floor(n))
}

function onSizeInput(v: string) {
  const n = Number(v)
  if (!Number.isFinite(n) || n <= 0) return
  settings.value.logMaxSizeMB = Math.min(1024, Math.floor(n))
}

onMounted(async () => {
  await Promise.all([loadSettings(), loadBinary()])
})
</script>

<template>
  <div class="page">
    <header class="page-head">
      <h1>设置</h1>
    </header>

    <div class="group">
      <div class="group-title">frpc 版本</div>

      <div class="row plain">
        <div class="row-main">
          <span class="version">{{ info?.installed ? info.version || '未知版本' : '未安装' }}</span>
        </div>
      </div>
    </div>

    <div class="group">
      <div class="group-title">日志</div>

      <div class="row">
        <div class="row-main">
          <div class="label">保留天数</div>
        </div>
        <div class="row-control">
          <md-outlined-text-field
            class="num"
            type="number"
            :value="String(settings.logRetentionDays)"
            @input="onRetentionInput(($event.target as HTMLInputElement).value)"
          ></md-outlined-text-field>
        </div>
      </div>

      <div class="row">
        <div class="row-main">
          <div class="label">单文件大小上限（MB）</div>
        </div>
        <div class="row-control">
          <md-outlined-text-field
            class="num"
            type="number"
            :value="String(settings.logMaxSizeMB)"
            @input="onSizeInput(($event.target as HTMLInputElement).value)"
          ></md-outlined-text-field>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.page {
  max-width: 640px;
  padding: 32px 36px 60px;
  display: flex;
  flex-direction: column;
  gap: 34px;
}
h1 {
  margin: 0;
  font-size: 24px;
  color: var(--od-text-bright);
  font-weight: 650;
}
.group {
  display: flex;
  flex-direction: column;
}
.group-title {
  font-size: 11.5px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.07em;
  color: var(--od-text-dim);
  padding-bottom: 8px;
  border-bottom: 1px solid var(--od-border);
}
.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 52px;
  padding: 8px 0;
  border-bottom: 1px solid rgba(62, 68, 81, 0.45);
}
.row.plain {
  border-bottom: none;
}
.row-main {
  min-width: 0;
}
.row-actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}
.row-control {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}
.version-line {
  display: flex;
  align-items: baseline;
  gap: 10px;
}
.version {
  font-size: 15px;
  font-weight: 600;
  color: var(--od-text-bright);
}
.label {
  font-size: 14px;
  color: var(--od-text);
}
.value {
  font-size: 12.5px;
  color: var(--od-text-dim);
  white-space: nowrap;
}
.pill {
  font-size: 11px;
  padding: 1px 8px;
  border-radius: 999px;
  border: 1px solid var(--od-border);
  color: var(--od-text-dim);
}
.pill.ok {
  color: var(--od-green);
  border-color: rgba(152, 195, 121, 0.4);
  background: rgba(152, 195, 121, 0.08);
}
.size {
  font-size: 12px;
  color: var(--od-text-dim);
  font-family: var(--font-mono);
}
.error {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--od-red);
  font-size: 13px;
  margin: 10px 0 0;
}
.error .material-symbols-outlined {
  font-size: 17px;
}
.update-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 12px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--od-bg-deep);
  border: 1px solid var(--od-border);
}
.kv {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  font-size: 13px;
}
.kv .k {
  color: var(--od-text-dim);
}
.kv .v {
  color: var(--od-text-bright);
}
.kv .v.mono {
  font-family: var(--font-mono);
  font-size: 12px;
}
.kv .v.warn {
  color: var(--od-yellow);
}
.kv .v.ok {
  color: var(--od-green);
}
.hint {
  margin: 10px 0 0;
  font-size: 12.5px;
  color: var(--od-text-dim);
  line-height: 1.6;
}
.num {
  width: 104px;
}

@media (max-width: 860px) {
  .page {
    padding: calc(54px + env(safe-area-inset-top)) 14px 40px;
  }
}
</style>
