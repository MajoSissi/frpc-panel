<script setup lang="ts">
import { ref, onMounted, watch, computed, onBeforeUnmount } from 'vue'
import { useRoute, useRouter, onBeforeRouteLeave } from 'vue-router'
import { api } from '../api'
import { usePanelStore } from '../store/panel'
import type { Instance, LogLine, LogFile } from '../types'
import ConfigEditor from '../components/ConfigEditor.vue'
import ConfDialog from '../components/ConfirmDialog.vue'
import InstanceDialog from '../components/InstanceDialog.vue'

const route = useRoute()
const router = useRouter()
const store = usePanelStore()
const id = computed(() => String(route.params.id))

const inst = ref<Instance | null>(null)
const tab = ref<'config' | 'logs'>('config')

// ---- 配置 ----
const config = ref('')
type Lang = 'toml' | 'yaml' | 'json' | 'ini'
const language = ref<Lang>('toml')

const editorRef = ref<InstanceType<typeof ConfigEditor>>()
const saving = ref(false)
const dirty = ref(false)
const savedConfig = ref('')
const saveError = ref('')
const errorLine = ref(0)
const showUnsaved = ref(false)
let pendingAction: (() => void) | null = null
const showConvert = ref(false)
const convertTo = ref<'toml' | 'yaml' | 'json' | 'ini'>('toml')
const converting = ref(false)
const convertError = ref('')

// ---- 日志 ----
const logLines = ref<LogLine[]>([])
const logLevel = ref('all')
const logKeyword = ref('')
const follow = ref(true)
const logLoading = ref(false)
const logFiles = ref<LogFile[]>([])
const logFile = ref('')
const logBox = ref<HTMLDivElement>()
let es: EventSource | null = null
let pollTimer: number | undefined
const confirmRestartOpen = ref(false)
const confirmCleanOpen = ref(false)
const showEdit = ref(false)
const confirmDeleteOpen = ref(false)

const logLevelOptions = ['info', 'debug', 'warn', 'error', 'trace']

const langOptions = [
  { value: 'toml', label: 'TOML' },
  { value: 'yaml', label: 'YAML' },
  { value: 'json', label: 'JSON' },
  { value: 'ini', label: 'INI' },
]

const convertOptions = computed(() => langOptions.filter((o) => o.value !== language.value))

async function loadInstance() {
  try {
    inst.value = await api.getInstance(id.value)
  } catch (e) {
    store.notify((e as Error).message, 'error')
    router.push('/instances')
  }
}

const configLogLevel = computed(() => detectLogLevel(config.value, language.value))

// detectLogLevel 读取当前编辑文本中的日志级别（未设置时视为 info）。
function detectLogLevel(text: string, lang: Lang): string {
  let level = ''
  if (lang === 'json') {
    try {
      const v = JSON.parse(text)
      if (v && typeof v.log === 'object' && typeof v.log.level === 'string') level = v.log.level
    } catch {
      /* 编辑中非法 JSON 时忽略 */
    }
    return (level || 'info').toLowerCase()
  }
  if (lang === 'toml') {
    let m = text.match(/^\s*log\.level\s*=\s*["']?([^"'\s#]+)/m)
    if (!m) {
      const sec = text.match(/^\s*\[log\]\s*$([\s\S]*?)(?=^\s*\[|\s*$)/m)
      if (sec) m = sec[1].match(/^\s*level\s*=\s*["']?([^"'\s#]+)/m)
    }
    return (m ? m[1] : 'info').toLowerCase()
  }
  if (lang === 'yaml') {
    let m = text.match(/^log:\s*\{[^}]*\blevel\s*:\s*["']?([^"'\s,}]+)/m)
    if (!m) {
      const sec = text.match(/^log:\s*(?:#.*)?\n((?:[ \t]+.*\n?)*)/m)
      if (sec) m = sec[1].match(/^\s+level\s*:\s*["']?([^"'\s#]+)/m)
    }
    return (m ? m[1] : 'info').toLowerCase()
  }
  // ini
  let m = text.match(/^\s*log_level\s*=\s*(\S+)/mi)
  if (!m) {
    const sec = text.match(/^\s*\[log\]\s*$([\s\S]*?)(?=^\s*\[|\s*$)/m)
    if (sec) m = sec[1].match(/^\s*level\s*=\s*(\S+)/mi)
  }
  return (m ? m[1] : 'info').toLowerCase()
}

async function setConfigLogLevel(level: string) {
  const before = config.value
  const hadDirty = dirty.value
  try {
    // 无未保存修改时直接保存；有未保存修改时仅局部修改当前文本，随手动保存一起提交
    const r = await api.setLogLevel(id.value, before, language.value, level, !hadDirty)
    config.value = r.raw
    if (!hadDirty) {
      savedConfig.value = r.raw
      dirty.value = false
      store.notify(`日志级别已设为 ${level.toUpperCase()}`, 'success')
    } else {
      onConfigInput(r.raw)
      store.notify(`日志级别已设为 ${level.toUpperCase()}，保存后生效`, 'success')
    }
    saveError.value = ''
  } catch (e: any) {
    config.value = before
    saveError.value = e.message || '设置日志级别失败'
  }
}

async function loadConfig() {
  const iid = id.value
  try {
    const r = await api.getConfig(iid)
    const f = r.format as Lang
    const fmt: Lang = f === 'yaml' || f === 'json' || f === 'ini' ? f : 'toml'
    if (fmt !== 'toml') {
      if (typeof r.raw === 'string') {
        config.value = r.raw
        savedConfig.value = r.raw
        language.value = fmt
      } else {
        // 服务端 TOML 已被外部改动，按保存时选择的格式重新转换展示
        try {
          const conv = await api.convertConfig(iid, 'toml', fmt, r.config)
          config.value = conv.config
          savedConfig.value = conv.config
          language.value = fmt
        } catch {
          config.value = r.config
          savedConfig.value = r.config
          language.value = 'toml'
        }
      }
    } else {
      config.value = r.config
      savedConfig.value = r.config
      language.value = 'toml'
    }
    dirty.value = false
    saveError.value = ''
    errorLine.value = 0
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

async function saveConfig() {
  saving.value = true
  saveError.value = ''
  errorLine.value = 0
  const lang = language.value
  try {
    let text = config.value
    if (lang !== 'toml') {
      const conv = await api.convertConfig(id.value, lang, 'toml', text)
      text = conv.config
    }
    const raw = lang !== 'toml' ? config.value : undefined
    const r = await api.putConfig(id.value, text, lang, raw)
    if (lang !== 'toml') {
      // 保留用户当前文本与格式，避免保存后重新编码导致字段顺序和等号空格被改写
      savedConfig.value = config.value
      language.value = lang
    } else {
      config.value = r.config
      savedConfig.value = r.config
      language.value = 'toml'
    }
    saveError.value = ''
    dirty.value = false
    store.notify('配置已保存', 'success')
  } catch (e: any) {
    saveError.value = e.message || '保存失败'
    if (e.line) {
      errorLine.value = e.line
      editorRef.value?.jumpToLine(e.line)
    }
  } finally {
    saving.value = false
  }
}

function onLanguageChange(e: Event) {
  language.value = (e.target as any).value as Lang
}

function onConfigInput(v: string) {
  config.value = v
  dirty.value = v !== savedConfig.value
}

// ---- 未保存更改守卫 ----
function guardUnsaved(action: () => void) {
  if (!dirty.value) {
    action()
    return
  }
  pendingAction = action
  showUnsaved.value = true
}

function cancelLeave() {
  pendingAction = null
  showUnsaved.value = false
}

function discardLeave() {
  const fn = pendingAction
  pendingAction = null
  showUnsaved.value = false
  dirty.value = false
  config.value = savedConfig.value
  fn?.()
}

async function saveAndLeave() {
  const fn = pendingAction
  await saveConfig()
  showUnsaved.value = false
  pendingAction = null
  if (dirty.value) return
  fn?.()
}

function switchTab(t: 'config' | 'logs') {
  if (tab.value === t) return
  guardUnsaved(() => {
    tab.value = t
  })
}

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (!dirty.value) return
  e.preventDefault()
  e.returnValue = ''
}

onBeforeRouteLeave((_to, _from, next) => {
  guardUnsaved(() => next())
})

function openConvert() {
  convertTo.value = language.value === 'toml' ? 'yaml' : 'toml'
  convertError.value = ''
  showConvert.value = true
}

async function convertConfig() {
  converting.value = true
  convertError.value = ''
  try {
    const r = await api.convertConfig(id.value, language.value, convertTo.value, config.value)
    config.value = r.config
    dirty.value = true
    language.value = r.format as Lang
    showConvert.value = false
    store.notify(`已转换为 ${r.format.toUpperCase()}，请检查后保存`, 'success')
  } catch (e: any) {
    convertError.value = e.message || '转换失败'
    if (e.line) {
      errorLine.value = e.line
      editorRef.value?.jumpToLine(e.line)
    }
  } finally {
    converting.value = false
  }
}

async function doAction(action: 'start' | 'stop' | 'restart') {
  try {
    if (action === 'start') await api.startInstance(id.value)
    else if (action === 'stop') await api.stopInstance(id.value)
    else await api.restartInstance(id.value)
    await loadInstance()
    store.notify(action === 'start' ? '已启动' : action === 'stop' ? '已停止' : '已重启', 'success')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

async function toggleAutostart(e: Event) {
  if (!inst.value) return
  const target = e.target as any
  const desired = !!target.selected
  const prev = inst.value.autostart
  try {
    const updated = await api.updateInstance(id.value, {
      name: inst.value.name,
      groupId: inst.value.groupId,
      autostart: desired,
    })
    inst.value = { ...inst.value, autostart: updated.autostart }
    await store.pollInstances()
    store.notify(updated.autostart ? '已开启自启动' : '已关闭自启动', 'success')
  } catch (err) {
    target.selected = prev
    store.notify((err as Error).message, 'error')
  }
}

// ---- 日志逻辑 ----
async function loadLogs() {
  logLoading.value = true
  try {
    const r = await api.getLogs(id.value, {
      level: logLevel.value === 'all' ? undefined : logLevel.value,
      keyword: logKeyword.value.trim() || undefined,
      limit: 1000,
      file: logFile.value || undefined,
    })
    logLines.value = r.lines
    scrollToBottom()
  } catch (e) {
    store.notify((e as Error).message, 'error')
  } finally {
    logLoading.value = false
  }
}

async function loadLogFiles() {
  try {
    logFiles.value = await api.listLogFiles(id.value)
  } catch {
    /* ignore */
  }
}

function fileLabel(f: LogFile): string {
  if (f.name === 'frpc.log') return '当前日志'
  const m = f.name.match(/frpc-(\d{4})-(\d{2})-(\d{2})T(\d{2})-(\d{2})-(\d{2})\.\d+\.log/)
  if (m) return `历史 ${m[1]}-${m[2]}-${m[3]} ${m[4]}:${m[5]}`
  return f.name
}

function scrollToBottom() {
  requestAnimationFrame(() => {
    const el = logBox.value
    if (el && follow.value) el.scrollTop = el.scrollHeight
  })
}

function levelMatch(line: string, level: string): boolean {
  if (level === 'all') return true
  const m = /\[([IWEDT])\]/.exec(line)
  const map: Record<string, string> = { I: 'info', W: 'warn', E: 'error', D: 'debug', T: 'trace' }
  const lv = m ? map[m[1]] : 'info'
  if (level === 'warn') return lv === 'warn' || lv === 'error'
  return lv === level
}

function startStream() {
  stopStream()
  if (!follow.value) return
  const params = new URLSearchParams()
  if (logFile.value) params.set('file', logFile.value)
  es = new EventSource(`/api/instances/${id.value}/logs/stream?${params}`)
  es.onmessage = (ev) => {
    try {
      const l: LogLine = JSON.parse(ev.data)
      if (logLevel.value !== 'all' && !levelMatch(l.raw, logLevel.value)) return
      if (logKeyword.value.trim() && !l.raw.toLowerCase().includes(logKeyword.value.trim().toLowerCase())) return
      logLines.value.push(l)
      if (logLines.value.length > 3000) logLines.value.splice(0, logLines.value.length - 3000)
      scrollToBottom()
    } catch { /* ignore */ }
  }
  es.onerror = () => {
    /* 浏览器自动重连 */
  }
}

function stopStream() {
  es?.close()
  es = null
}

watch([logLevel, logKeyword, logFile], () => {
  if (tab.value !== 'logs') return
  if (follow.value) {
    loadLogs()
    startStream()
  } else {
    loadLogs()
  }
})

watch(follow, (v) => {
  if (tab.value !== 'logs') return
  if (v) {
    loadLogs()
    startStream()
  } else {
    stopStream()
  }
})

watch(tab, (t) => {
  if (t === 'logs') {
    loadLogFiles()
    loadLogs()
    startStream()
  } else {
    stopStream()
  }
})

async function cleanLogs() {
  try {
    await api.cleanLogs(id.value)
    logLines.value = []
    store.notify('日志已清空', 'success')
    confirmCleanOpen.value = false
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

function exportLogs() {
  window.open(
    api.exportLogsUrl(id.value, {
      level: logLevel.value === 'all' ? undefined : logLevel.value,
      keyword: logKeyword.value.trim() || undefined,
      file: logFile.value || undefined,
    }),
    '_blank',
  )
}

const lineClass = (lv: string) => `lv-${lv}`

async function deleteInstance() {
  try {
    await api.deleteInstance(id.value)
    confirmDeleteOpen.value = false
    stopStream()
    store.notify('实例已删除', 'success')
    await store.pollInstances()
    router.push('/instances')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

async function onEdited() {
  await loadInstance()
  await store.pollInstances()
}

watch(id, async (v, old) => {
  if (!v || v === old) return
  saveError.value = ''
  errorLine.value = 0
  dirty.value = false
  savedConfig.value = ''
  confirmRestartOpen.value = false
  confirmCleanOpen.value = false
  confirmDeleteOpen.value = false
  showEdit.value = false
  if (tab.value === 'logs') {
    await Promise.all([loadInstance(), loadConfig(), loadLogFiles()])
    await loadLogs()
    startStream()
  } else {
    await Promise.all([loadInstance(), loadConfig()])
  }
})

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    if (tab.value === 'config') saveConfig()
  }
}

onMounted(async () => {
  window.addEventListener('keydown', onGlobalKeydown)
  window.addEventListener('beforeunload', onBeforeUnload)
  await Promise.all([loadInstance(), loadConfig()])
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  window.removeEventListener('beforeunload', onBeforeUnload)
  stopStream()
})

const statusMeta: Record<string, { label: string; cls: string }> = {
  running: { label: '运行中', cls: 'ok' },
  stopped: { label: '已停止', cls: 'muted' },
  error: { label: '错误', cls: 'err' },
  starting: { label: '启动中', cls: 'warn' },
}
</script>

<template>
  <div class="page">
    <header class="head">
      <div class="head-left">
        <h1>{{ inst?.name || '加载中…' }}</h1>
        <div class="head-meta">
          <span v-if="inst" class="chip">{{ store.groupName(inst.groupId) }}</span>
          <span v-if="inst?.pid" class="mono">PID {{ inst.pid }}</span>
          <span class="mono">{{ id }}</span>
        </div>
      </div>
      <div class="head-actions">
        <md-filled-tonal-button
          v-if="inst && inst.status !== 'running' && inst.status !== 'starting'"
          @click="doAction('start')"
        >
          <span slot="icon" class="material-symbols-outlined">play_arrow</span>启动
        </md-filled-tonal-button>
        <md-outlined-button v-if="inst && (inst.status === 'running' || inst.status === 'starting')" @click="doAction('stop')">
          <span slot="icon" class="material-symbols-outlined">stop</span>停止
        </md-outlined-button>
        <md-outlined-button @click="confirmRestartOpen = true">
          <span slot="icon" class="material-symbols-outlined">restart_alt</span>重启
        </md-outlined-button>
        <md-text-button title="编辑实例" @click="showEdit = true">
          <span slot="icon" class="material-symbols-outlined">edit</span>编辑
        </md-text-button>
        <md-text-button title="删除实例" @click="confirmDeleteOpen = true">
          <span slot="icon" class="material-symbols-outlined">delete</span>删除
        </md-text-button>
        <label class="autostart" title="服务启动时自动启动该实例">
          <span>自启动</span>
          <md-switch :selected="!!inst?.autostart" @change="toggleAutostart"></md-switch>
        </label>
      </div>
    </header>

    <div v-if="inst?.lastError" class="error-banner">
      <span class="material-symbols-outlined">error</span>
      {{ inst.lastError }}
    </div>

    <div class="tabbar">
      <button class="tab" :class="{ active: tab === 'config' }" @click="switchTab('config')">
        <span class="material-symbols-outlined">description</span>配置
      </button>
      <button class="tab" :class="{ active: tab === 'logs' }" @click="switchTab('logs')">
        <span class="material-symbols-outlined">receipt_long</span>日志
      </button>
    </div>

    <!-- 配置 -->
    <section v-show="tab === 'config'" class="panel config-panel">
      <div class="toolbar">
        <md-outlined-select label="语言 / 格式" :value="language" @change="onLanguageChange($event)">
          <md-select-option v-for="o in langOptions" :key="o.value" :value="o.value">
            <div slot="headline">{{ o.label }}</div>
          </md-select-option>
        </md-outlined-select>
        <md-text-button @click="openConvert">
          <span slot="icon" class="material-symbols-outlined">translate</span>转换格式
        </md-text-button>
        <span class="spacer"></span>
        <md-outlined-select
          class="log-level-select"
          label="日志级别"
          :value="configLogLevel"
          @change="setConfigLogLevel(($event.target as any).value)"
        >
          <md-select-option v-for="lv in logLevelOptions" :key="lv" :value="lv">
            <div slot="headline">{{ lv.toUpperCase() }}</div>
          </md-select-option>
        </md-outlined-select>
        <span v-if="dirty" class="unsaved"><span class="unsaved-dot"></span>未保存更改</span>
        <md-filled-button :disabled="saving" @click="saveConfig">
          <span slot="icon" class="material-symbols-outlined">save</span>保存
        </md-filled-button>
      </div>

      <p v-if="saveError" class="save-error">
        <span class="material-symbols-outlined">error</span>{{ saveError }}
      </p>

      <div class="editor-area">
        <ConfigEditor
          ref="editorRef"
          :model-value="config"
          :language="language"
          @update:model-value="onConfigInput"
          @save="saveConfig"
        />
      </div>
    </section>

    <!-- 日志 -->
    <section v-show="tab === 'logs'" class="panel log-panel">
      <div class="toolbar">
        <md-outlined-select label="级别" :value="logLevel" @change="logLevel = ($event.target as any).value">
          <md-select-option value="all"><div slot="headline">全部</div></md-select-option>
          <md-select-option value="info"><div slot="headline">INFO</div></md-select-option>
          <md-select-option value="warn"><div slot="headline">WARN</div></md-select-option>
          <md-select-option value="error"><div slot="headline">ERROR</div></md-select-option>
          <md-select-option value="debug"><div slot="headline">DEBUG</div></md-select-option>
        </md-outlined-select>
        <md-outlined-select label="日志文件" :value="logFile" @change="logFile = ($event.target as any).value">
          <md-select-option value=""><div slot="headline">全部</div></md-select-option>
          <md-select-option v-for="f in logFiles" :key="f.name" :value="f.name">
            <div slot="headline">{{ fileLabel(f) }}</div>
          </md-select-option>
        </md-outlined-select>
        <md-outlined-text-field
          class="kw"
          placeholder="关键字搜索"
          @input="logKeyword = ($event.target as HTMLInputElement).value"
        >
          <span slot="leading-icon" class="material-symbols-outlined">search</span>
        </md-outlined-text-field>
        <label class="follow">
          <md-switch :selected="follow" @change="follow = ($event.target as any).selected"></md-switch>
          <span>跟随滚动</span>
        </label>
        <span class="spacer"></span>
        <div class="log-actions">
          <md-text-button @click="loadLogs">
            <span slot="icon" class="material-symbols-outlined">refresh</span>刷新
          </md-text-button>
          <md-text-button @click="exportLogs">
            <span slot="icon" class="material-symbols-outlined">download</span>导出
          </md-text-button>
          <md-text-button @click="confirmCleanOpen = true">
            <span slot="icon" class="material-symbols-outlined">delete_sweep</span>清空
          </md-text-button>
        </div>
      </div>

      <div ref="logBox" class="log-box">
        <div v-if="logLines.length === 0" class="log-empty">暂无日志</div>
        <div v-for="(l, i) in logLines" :key="i" class="log-line" :class="lineClass(l.level)">
          <span class="log-time">{{ l.time }}</span>
          <span class="log-level">{{ l.level.toUpperCase() }}</span>
          <span class="log-msg">{{ l.msg }}</span>
        </div>
      </div>
    </section>

    <!-- 格式转换对话框 -->
    <md-dialog :open="showConvert" @closed="showConvert = false">
      <div slot="headline">转换配置格式</div>
      <div slot="content" class="convert-form">
        <p class="convert-hint">将当前 {{ language.toUpperCase() }} 内容转换为：</p>
        <md-outlined-select label="目标格式" :value="convertTo" @change="convertTo = ($event.target as any).value">
          <md-select-option v-for="o in convertOptions" :key="o.value" :value="o.value">
            <div slot="headline">{{ o.label }}</div>
          </md-select-option>
        </md-outlined-select>
        <p v-if="convertError" class="save-error" style="margin: 8px 0 0">
          <span class="material-symbols-outlined">error</span>{{ convertError }}
        </p>
      </div>
      <div slot="actions">
        <md-text-button @click="showConvert = false">取消</md-text-button>
        <md-filled-button :disabled="converting" @click="convertConfig">转换</md-filled-button>
      </div>
    </md-dialog>

    <ConfDialog
      :open="confirmRestartOpen"
      title="重启实例"
      message="确定要重启该实例吗？正在进行的隧道连接会短暂中断。"
      confirm-text="重启"
      @confirm="confirmRestartOpen = false; doAction('restart')"
      @cancel="confirmRestartOpen = false"
    />
    <ConfDialog
      :open="confirmDeleteOpen"
      title="删除实例"
      :message="`确定删除实例「${inst?.name || ''}」吗？其配置和日志也会一并删除。`"
      confirm-text="删除"
      danger
      @confirm="deleteInstance"
      @cancel="confirmDeleteOpen = false"
    />
    <ConfDialog
      :open="confirmCleanOpen"
      title="清空日志"
      message="确定清空该实例的所有日志文件吗？此操作不可恢复。"
      confirm-text="清空"
      danger
      @confirm="cleanLogs"
      @cancel="confirmCleanOpen = false"
    />
    <!-- 未保存提示 -->
    <md-dialog :open="showUnsaved" @closed="cancelLeave">
      <div slot="headline">未保存的更改</div>
      <div slot="content" class="unsaved-body">
        当前配置有修改尚未保存，是否先保存再继续？
      </div>
      <div slot="actions">
        <md-text-button @click="cancelLeave">取消</md-text-button>
        <md-text-button @click="discardLeave">不保存</md-text-button>
        <md-filled-button :disabled="saving" @click="saveAndLeave">保存</md-filled-button>
      </div>
    </md-dialog>

    <InstanceDialog :open="showEdit" :instance="inst" @close="showEdit = false" @saved="onEdited" />
  </div>
</template>

<style scoped>
.page {
  padding: 24px 32px 32px;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}
.head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
}
h1 {
  margin: 0 0 6px;
  font-size: 22px;
  color: var(--od-text-bright);
  font-weight: 650;
}
.head-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--od-text-dim);
  flex-wrap: wrap;
}
.chip {
  padding: 1px 8px;
  border-radius: 6px;
  background: var(--od-bg-hover);
  color: var(--od-cyan);
}
.mono {
  font-family: var(--font-mono);
  font-size: 11px;
}
.badge {
  font-size: 12px;
  padding: 2px 9px;
  border-radius: 999px;
  border: 1px solid var(--od-border);
}
.badge.ok {
  color: var(--od-green);
  border-color: rgba(152, 195, 121, 0.4);
  background: rgba(152, 195, 121, 0.08);
}
.badge.err {
  color: var(--od-red);
  border-color: rgba(224, 108, 117, 0.4);
  background: rgba(224, 108, 117, 0.08);
}
.badge.warn {
  color: var(--od-yellow);
  border-color: rgba(229, 192, 123, 0.4);
}
.badge.muted {
  color: var(--od-text-dim);
}
.head-actions {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
.autostart {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: 2px;
  font-size: 13px;
  color: var(--od-text-dim);
  white-space: nowrap;
  cursor: pointer;
}
.autostart md-switch {
  margin: 0;
}
.log-level-select {
  width: 128px;
  --md-outlined-field-container-height: 40px;
}
.error-banner {
  margin-top: 12px;
  padding: 9px 12px;
  border-radius: 10px;
  background: rgba(224, 108, 117, 0.12);
  border: 1px solid rgba(224, 108, 117, 0.35);
  color: #f1a2a9;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}
.error-banner .material-symbols-outlined {
  font-size: 18px;
}
.tabbar {
  display: flex;
  gap: 4px;
  margin-top: 18px;
  border-bottom: 1px solid var(--od-border);
}
.tab {
  background: none;
  border: none;
  color: var(--od-text-dim);
  padding: 9px 16px;
  border-radius: 10px 10px 0 0;
  cursor: pointer;
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 14px;
  font-weight: 550;
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
}
.tab:hover {
  color: var(--od-text-bright);
  background: var(--od-bg-hover);
}
.tab.active {
  color: var(--md-sys-color-primary);
  border-bottom-color: var(--md-sys-color-primary);
  background: rgba(97, 175, 239, 0.06);
}
.tab .material-symbols-outlined {
  font-size: 19px;
}
.panel {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding-top: 14px;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}
.toolbar md-outlined-select {
  width: 150px;
  min-width: 150px;
  max-width: 150px;
}
.toolbar .kw {
  width: 160px;
}
.log-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}
.log-actions md-text-button {
  flex-shrink: 0;
  --md-text-button-leading-space: 8px;
  --md-text-button-trailing-space: 8px;
  --md-text-button-icon-size: 18px;
  --md-text-button-height: 40px;
}
.log-actions md-text-button .material-symbols-outlined {
  font-size: 18px;
}
.spacer {
  flex: 1;
}
.follow {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  color: var(--od-text-dim);
  white-space: nowrap;
}
.unsaved {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  border: 1px solid rgba(229, 192, 123, 0.35);
  background: rgba(229, 192, 123, 0.10);
  color: var(--od-yellow);
  font-size: 12px;
  font-weight: 550;
  line-height: 1.4;
}
.unsaved-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--od-yellow);
}
.unsaved-body {
  font-size: 13.5px;
  color: var(--od-text);
  line-height: 1.6;
}
.save-error {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--od-red);
  font-size: 13px;
  margin: 0 0 8px;
}
.save-error .material-symbols-outlined {
  font-size: 17px;
}
.editor-area {
  flex: 1;
  min-height: 0;
}
/* 日志 */
.log-box {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: #1b1f26;
  border: 1px solid var(--od-border);
  border-radius: 12px;
  padding: 12px 14px;
  font-family: var(--font-mono);
  font-size: 12.5px;
  line-height: 1.65;
}
.log-empty {
  color: var(--od-text-dim);
  padding: 24px;
  text-align: center;
}
.log-line {
  display: flex;
  gap: 10px;
  align-items: flex-start;
}
.log-time {
  color: #5c6370;
  flex-shrink: 0;
}
.log-level {
  flex-shrink: 0;
  width: 46px;
  font-weight: 600;
}
.log-msg {
  color: var(--od-text);
  flex: 1;
  min-width: 0;
  white-space: pre-wrap;
  word-break: break-word;
  overflow-wrap: anywhere;
}
.log-line.lv-info .log-level {
  color: var(--od-blue);
}
.log-line.lv-warn .log-level {
  color: var(--od-yellow);
}
.log-line.lv-warn .log-msg {
  color: #d8c58f;
}
.log-line.lv-error .log-level,
.log-line.lv-error .log-msg {
  color: var(--od-red);
}
.log-line.lv-debug .log-level {
  color: var(--od-purple);
}
.log-line.lv-debug .log-msg {
  color: #8c9bb5;
}
.convert-form {
  width: min(360px, 70vw);
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 4px;
}
.convert-hint {
  margin: 0;
  font-size: 13px;
  color: var(--od-text-dim);
}
.import-area:focus {
  border-color: var(--md-sys-color-primary);
}

@media (max-width: 860px) {
  .page {
    height: auto;
    min-height: 100%;
    overflow: visible;
    padding: calc(54px + env(safe-area-inset-top)) 14px 18px;
  }
  .panel {
    flex: none;
  }
  .editor-area,
  .log-box {
    flex: none;
    height: 58vh;
    min-height: 260px;
  }
  h1 {
    font-size: 19px;
  }
  .head {
    gap: 10px;
  }
  .head-actions {
    width: 100%;
    gap: 6px;
  }
  .head-actions md-filled-tonal-button,
  .head-actions md-outlined-button,
  .head-actions md-text-button {
    --md-filled-tonal-button-height: 36px;
    --md-outlined-button-height: 36px;
    --md-text-button-height: 36px;
  }
  .toolbar md-outlined-select,
  .toolbar md-outlined-text-field {
    --md-outlined-field-container-height: 48px;
  }
  .config-panel .toolbar {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
    align-items: center;
  }
  .config-panel .toolbar md-outlined-select,
  .config-panel .log-level-select {
    width: 100%;
    min-width: 0;
    max-width: none;
  }
  .config-panel .toolbar .spacer {
    display: none;
  }
  .config-panel .toolbar > md-text-button,
  .config-panel .toolbar > md-filled-button {
    justify-self: start;
  }
  .log-panel .toolbar {
    gap: 8px;
  }
  .log-panel .toolbar md-outlined-select {
    width: calc(50% - 4px);
    min-width: 0;
    max-width: none;
  }
  .log-panel .toolbar .kw {
    width: 100%;
    flex: 1 1 100%;
  }
  .log-panel .toolbar .spacer {
    display: none;
  }
  .log-panel .toolbar .follow {
    flex: 1 1 auto;
  }
  .log-panel .toolbar .log-actions {
    flex: 1 1 auto;
    justify-content: flex-end;
  }
  .log-box {
    font-size: 11.5px;
    padding: 10px;
  }
  .log-time {
    display: none;
  }
  .tabbar {
    margin-top: 12px;
  }
  .convert-form {
    width: min(360px, 84vw);
  }
}
</style>
