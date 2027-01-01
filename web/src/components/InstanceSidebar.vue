<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { usePanelStore } from '../store/panel'
import type { Group, Instance } from '../types'
import { api } from '../api'
import InstanceDialog from './InstanceDialog.vue'
import ConfirmDialog from './ConfirmDialog.vue'

const props = defineProps<{ mobileOpen?: boolean }>()

const store = usePanelStore()
const route = useRoute()
const router = useRouter()

const search = ref('')
const showCreate = ref(false)
const createDirId = ref(0)
const showEdit = ref(false)
const editTarget = ref<Instance | null>(null)

const showNewDir = ref(false)
const newDirName = ref('')
const creatingDir = ref(false)
const renameTarget = ref<Group | null>(null)
const renameValue = ref('')
const deleteDirTarget = ref<Group | null>(null)
const deleteInstTarget = ref<Instance | null>(null)

const busy = ref<Record<string, boolean>>({})
const collapsed = ref<Set<number>>(new Set())

interface MenuState {
  open: boolean
  x: number
  y: number
  kind: 'dir' | 'inst'
  group: Group | null
  inst: Instance | null
}
const menu = ref<MenuState>({ open: false, x: 0, y: 0, kind: 'dir', group: null, inst: null })

const selectedId = computed(() => (route.name === 'instance' ? String(route.params.id) : ''))
const kw = computed(() => search.value.trim().toLowerCase())

const matched = computed(() =>
  store.instances.filter((i) => {
    if (!kw.value) return true
    return i.name.toLowerCase().includes(kw.value) || i.id.toLowerCase().includes(kw.value)
  }),
)

const looseInstances = computed(() => matched.value.filter((i) => i.groupId === 0))

const dirs = computed(() =>
  store.groups.map((g) => ({
    group: g,
    instances: matched.value.filter((i) => i.groupId === g.id),
  })),
)

const visibleDirs = computed(() => dirs.value.filter((d) => !kw.value || d.instances.length > 0))

interface TreeNode {
  group: Group | null
  key: number
  instances: Instance[]
}

const tree = computed<TreeNode[]>(() => {
  const nodes: TreeNode[] = []
  if (looseInstances.value.length > 0) {
    nodes.push({ group: null, key: 0, instances: looseInstances.value })
  }
  for (const d of visibleDirs.value) {
    nodes.push({ group: d.group, key: d.group.id, instances: d.instances })
  }
  return nodes
})

const hasResult = computed(() => tree.value.length > 0)

function isExpanded(id: number) {
  if (kw.value) return true
  return !collapsed.value.has(id)
}

function toggleDir(id: number) {
  if (collapsed.value.has(id)) collapsed.value.delete(id)
  else collapsed.value.add(id)
  collapsed.value = new Set(collapsed.value)
}


function select(inst: Instance) {
  router.push({ name: 'instance', params: { id: inst.id } })
}

async function toggleRun(inst: Instance) {
  busy.value[inst.id] = true
  try {
    if (inst.status === 'running' || inst.status === 'starting') await api.stopInstance(inst.id)
    else await api.startInstance(inst.id)
    await store.pollInstances()
  } catch (e) {
    store.notify((e as Error).message, 'error')
  } finally {
    busy.value[inst.id] = false
  }
}

function openCreateIn(dirId: number) {
  createDirId.value = dirId
  showCreate.value = true
}

function onCreated(inst: Instance) {
  store.pollInstances()
  router.push({ name: 'instance', params: { id: inst.id } })
}

function onEdited() {
  store.pollInstances()
}

// ---- 目录 ----
function openNewDirDialog() {
  newDirName.value = ''
  showNewDir.value = true
}

async function createDirectory() {
  const n = newDirName.value.trim()
  if (!n) return
  creatingDir.value = true
  try {
    await store.createGroup(n)
    showNewDir.value = false
    newDirName.value = ''
    store.notify(`已创建目录「${n}」`, 'success')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  } finally {
    creatingDir.value = false
  }
}

function startRename(g: Group) {
  renameTarget.value = g
  renameValue.value = g.name
}

async function confirmRename() {
  const g = renameTarget.value
  const n = renameValue.value.trim()
  if (!g || !n) return
  try {
    await store.updateGroup(g.id, n)
    renameTarget.value = null
    store.notify('目录已重命名', 'success')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

async function confirmDeleteDir() {
  const g = deleteDirTarget.value
  if (!g) return
  try {
    await store.deleteGroup(g.id)
    await store.pollInstances()
    store.notify(`已删除目录「${g.name}」`, 'success')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  } finally {
    deleteDirTarget.value = null
  }
}

async function confirmDeleteInst() {
  const inst = deleteInstTarget.value
  if (!inst) return
  try {
    await api.deleteInstance(inst.id)
    await store.pollInstances()
    if (selectedId.value === inst.id) router.push('/instances')
    store.notify(`已删除实例「${inst.name}」`, 'success')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  } finally {
    deleteInstTarget.value = null
  }
}

// ---- 右键菜单 ----
function openDirMenu(e: MouseEvent, g: Group) {
  openMenu(e, 'dir', g, null)
}

function openInstMenu(e: MouseEvent, inst: Instance) {
  openMenu(e, 'inst', null, inst)
}

function openMenu(e: MouseEvent, kind: 'dir' | 'inst', group: Group | null, inst: Instance | null) {
  menu.value = {
    open: true,
    x: Math.min(e.clientX, window.innerWidth - 200),
    y: Math.min(e.clientY, window.innerHeight - 260),
    kind,
    group,
    inst,
  }
}

function closeMenu() {
  if (menu.value.open) menu.value.open = false
}

function menuNewInstance() {
  const g = menu.value.group
  closeMenu()
  if (g) openCreateIn(g.id)
}

function menuRenameDir() {
  const g = menu.value.group
  closeMenu()
  if (g) startRename(g)
}

function menuDeleteDir() {
  const g = menu.value.group
  closeMenu()
  if (g) deleteDirTarget.value = g
}

function menuEditInst() {
  const inst = menu.value.inst
  closeMenu()
  if (inst) {
    editTarget.value = inst
    showEdit.value = true
  }
}

function menuToggleRunInst() {
  const inst = menu.value.inst
  closeMenu()
  if (inst) toggleRun(inst)
}

function menuDeleteInst() {
  const inst = menu.value.inst
  closeMenu()
  if (inst) deleteInstTarget.value = inst
}

function menuMoveInst(gid: number) {
  const inst = menu.value.inst
  closeMenu()
  if (inst) moveInstanceTo(inst, gid)
}

async function moveInstanceTo(inst: Instance, gid: number) {
  if (inst.groupId === gid) return
  try {
    await api.updateInstance(inst.id, { name: inst.name, groupId: gid })
    await store.pollInstances()
    store.notify(`已移动到「${gid === 0 ? '未分类' : store.groupName(gid)}」`, 'success')
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
}

onMounted(async () => {
  window.addEventListener('mousedown', closeMenu)
  window.addEventListener('keydown', closeMenu)
  try {
    await store.refresh()
  } catch (e) {
    store.notify((e as Error).message, 'error')
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('mousedown', closeMenu)
  window.removeEventListener('keydown', closeMenu)
})
</script>

<template>
  <aside class="sidebar" :class="{ 'mobile-open': props.mobileOpen }">
    <div class="search-row">
      <md-outlined-text-field
        class="search-field"
        placeholder="搜索实例"
        :value="search"
        @input="search = ($event.target as HTMLInputElement).value"
      >
        <span slot="leading-icon" class="material-symbols-outlined">search</span>
      </md-outlined-text-field>
      <md-icon-button class="new-dir-btn" title="新建目录" @click="openNewDirDialog">
        <span class="material-symbols-outlined">create_new_folder</span>
      </md-icon-button>
    </div>

    <div class="list" @contextmenu.self.prevent>
      <div v-if="store.instances.length === 0 && store.groups.length === 0" class="empty">
        <span class="material-symbols-outlined">dns</span>
        <p>还没有实例</p>
      </div>
      <div v-else-if="!hasResult" class="empty">
        <span class="material-symbols-outlined">search_off</span>
        <p>没有匹配的实例</p>
      </div>

      <template v-else>
        <div v-for="node in tree" :key="node.key" class="dir" :class="{ root: !node.group }">
          <div
            class="dir-row"
            @click="node.group && toggleDir(node.key)"
            @contextmenu.prevent.stop="node.group ? openDirMenu($event, node.group) : undefined"
          >
            <span
              v-if="node.group"
              class="chevron material-symbols-outlined"
              :class="{ open: isExpanded(node.key) }"
            >
              chevron_right
            </span>
            <span v-else class="chevron-spacer"></span>
            <span class="folder-icon material-symbols-outlined">
              {{ !node.group || isExpanded(node.key) ? 'folder_open' : 'folder' }}
            </span>
            <span class="dir-name">{{ node.group ? node.group.name : '未分类' }}</span>
            <button class="dir-add-btn" title="新建实例" @click.stop="openCreateIn(node.key)">
              <span class="material-symbols-outlined">add</span>
            </button>
          </div>

          <div v-if="!node.group || isExpanded(node.key)" class="dir-children">
            <div v-if="node.instances.length === 0" class="dir-empty">空目录</div>
            <div
              v-for="inst in node.instances"
              :key="inst.id"
              class="row"
              :class="{ selected: selectedId === inst.id }"
              @click="select(inst)"
              @contextmenu.prevent.stop="openInstMenu($event, inst)"
            >
              <span class="dot" :class="inst.status"></span>
              <div class="row-main">
                <div class="row-title">
                  <span class="name">{{ inst.name }}</span>
                </div>
                <div v-if="inst.status === 'running' && inst.proxies?.length" class="row-sub">
                  <span class="proxies">{{ inst.proxies.length }} 条隧道</span>
                </div>
              </div>
              <button
                class="run-btn"
                :class="{ stop: inst.status === 'running' || inst.status === 'starting' }"
                :disabled="busy[inst.id]"
                :title="inst.status === 'running' || inst.status === 'starting' ? '停止' : '启动'"
                @click.stop="toggleRun(inst)"
              >
                <span class="material-symbols-outlined">
                  {{ inst.status === 'running' || inst.status === 'starting' ? 'stop' : 'play_arrow' }}
                </span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <footer class="foot">
      <RouterLink to="/settings" class="settings-link" :class="{ active: route.name === 'settings' }">
        <span class="material-symbols-outlined">settings</span>
        <span>设置</span>
      </RouterLink>
    </footer>

    <InstanceDialog
      :open="showCreate"
      :instance="null"
      :default-group-id="createDirId"
      @close="showCreate = false"
      @saved="onCreated"
    />
    <InstanceDialog :open="showEdit" :instance="editTarget" @close="showEdit = false" @saved="onEdited" />

    <md-dialog :open="showNewDir" @closed="showNewDir = false">
      <div slot="headline">新建目录</div>
      <div slot="content" class="dir-dialog">
        <md-outlined-text-field
          label="目录名称"
          :value="newDirName"
          @input="newDirName = ($event.target as HTMLInputElement).value"
          @keydown.enter="createDirectory"
        ></md-outlined-text-field>
      </div>
      <div slot="actions">
        <md-text-button @click="showNewDir = false">取消</md-text-button>
        <md-filled-button :disabled="creatingDir || !newDirName.trim()" @click="createDirectory">
          创建
        </md-filled-button>
      </div>
    </md-dialog>

    <md-dialog :open="!!renameTarget" @closed="renameTarget = null">
      <div slot="headline">重命名目录</div>
      <div slot="content" class="dir-dialog">
        <md-outlined-text-field
          label="目录名称"
          :value="renameValue"
          @input="renameValue = ($event.target as HTMLInputElement).value"
          @keydown.enter="confirmRename"
        ></md-outlined-text-field>
      </div>
      <div slot="actions">
        <md-text-button @click="renameTarget = null">取消</md-text-button>
        <md-filled-button @click="confirmRename">保存</md-filled-button>
      </div>
    </md-dialog>

    <ConfirmDialog
      :open="!!deleteDirTarget"
      title="删除目录"
      :message="deleteDirTarget ? `确定删除目录「${deleteDirTarget.name}」吗？目录内的实例会变为未分类状态。` : ''"
      confirm-text="删除"
      danger
      @confirm="confirmDeleteDir"
      @cancel="deleteDirTarget = null"
    />
    <ConfirmDialog
      :open="!!deleteInstTarget"
      title="删除实例"
      :message="deleteInstTarget ? `确定删除实例「${deleteInstTarget.name}」吗？其配置和日志也会一并删除。` : ''"
      confirm-text="删除"
      danger
      @confirm="confirmDeleteInst"
      @cancel="deleteInstTarget = null"
    />

    <div
      v-if="menu.open"
      class="ctx-menu"
      :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
      @mousedown.stop
      @contextmenu.prevent
    >
      <template v-if="menu.kind === 'inst'">
        <button class="ctx-item" @click="menuEditInst">
          <span class="material-symbols-outlined">edit</span>重命名
        </button>
        <button class="ctx-item" @click="menuToggleRunInst">
          <span class="material-symbols-outlined">
            {{ menu.inst?.status === 'running' || menu.inst?.status === 'starting' ? 'stop' : 'play_arrow' }}
          </span>
          {{ menu.inst?.status === 'running' || menu.inst?.status === 'starting' ? '停止' : '启动' }}
        </button>
        <div class="ctx-sep"></div>
        <div class="ctx-label">移动到</div>
        <button
          v-for="g in store.groups"
          :key="g.id"
          class="ctx-item"
          :disabled="menu.inst?.groupId === g.id"
          @click="menuMoveInst(g.id)"
        >
          <span class="material-symbols-outlined">folder</span>{{ g.name }}
          <span v-if="menu.inst?.groupId === g.id" class="ctx-check material-symbols-outlined">check</span>
        </button>
        <button
          class="ctx-item"
          :disabled="menu.inst?.groupId === 0"
          @click="menuMoveInst(0)"
        >
          <span class="material-symbols-outlined">folder_off</span>未分类
          <span v-if="menu.inst?.groupId === 0" class="ctx-check material-symbols-outlined">check</span>
        </button>
        <div class="ctx-sep"></div>
        <button class="ctx-item danger" @click="menuDeleteInst">
          <span class="material-symbols-outlined">delete</span>删除
        </button>
      </template>
      <template v-else>
        <button class="ctx-item" @click="menuNewInstance">
          <span class="material-symbols-outlined">add</span>新建实例
        </button>
        <button class="ctx-item" @click="menuRenameDir">
          <span class="material-symbols-outlined">edit</span>重命名
        </button>
        <div class="ctx-sep"></div>
        <button class="ctx-item danger" @click="menuDeleteDir">
          <span class="material-symbols-outlined">delete</span>删除
        </button>
      </template>
    </div>
  </aside>
</template>

<style scoped>
.sidebar {
  width: 320px;
  flex-shrink: 0;
  background: var(--od-bg-deep);
  border-right: 1px solid var(--od-border);
  display: flex;
  flex-direction: column;
  height: 100vh;
  min-height: 0;
}
.search-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 14px 12px 8px;
}
.search-field {
  flex: 1;
  min-width: 0;
}
.new-dir-btn {
  --md-icon-button-icon-size: 20px;
  color: var(--od-text-dim);
  flex-shrink: 0;
}
.new-dir-btn:hover {
  color: var(--od-text-bright);
}
.list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0 8px 8px;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.empty {
  text-align: center;
  color: var(--od-text-dim);
  padding: 48px 0;
  font-size: 13px;
}
.empty .material-symbols-outlined {
  font-size: 36px;
  color: #4b5263;
}
.dir {
  display: flex;
  flex-direction: column;
}
.dir-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 6px 7px 8px;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 8px;
  color: var(--od-text);
  cursor: pointer;
  text-align: left;
  width: 100%;
  transition: background 0.12s, border-color 0.12s;
}
.dir-row:hover {
  background: var(--od-bg-hover);
}
.dir-row.root {
  cursor: default;
}
.dir-row.root:hover {
  background: transparent;
}
.chevron {
  font-size: 18px;
  color: var(--od-text-dim);
  transition: transform 0.15s;
  flex-shrink: 0;
}
.chevron.open {
  transform: rotate(90deg);
}
.chevron-spacer {
  width: 18px;
  flex-shrink: 0;
}
.folder-icon {
  font-size: 18px;
  color: var(--od-yellow);
  flex-shrink: 0;
}
.dir-name {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--od-text-bright);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dir-count {
  margin-left: auto;
  font-size: 11px;
  color: var(--od-text-dim);
}
.dir-add-btn {
  margin-left: auto;
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--od-text-dim);
  padding: 0;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  line-height: 1;
  flex-shrink: 0;
  opacity: 0;
  transition: opacity 0.12s, background 0.12s, color 0.12s;
}
.dir-row:hover .dir-add-btn {
  opacity: 1;
}
.dir-add-btn:hover {
  background: rgba(97, 175, 239, 0.18);
  color: var(--od-blue);
}
.dir-add-btn .material-symbols-outlined {
  font-size: 18px;
  line-height: 1;
  display: block;
}
.dir-children {
  display: flex;
  flex-direction: column;
  gap: 1px;
  padding-left: 16px;
  margin-top: 2px;
}
.dir-empty {
  padding: 8px 10px;
  font-size: 12px;
  color: #5c6370;
}
.row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 6px 7px 8px;
  border-radius: 8px;
  cursor: pointer;
  border: 1px solid transparent;
  transition: background 0.12s, border-color 0.12s, opacity 0.12s;
}
.row:hover:not(.selected) {
  background: var(--od-bg-hover);
}
.row.selected {
  background: rgba(97, 175, 239, 0.14);
  border-color: rgba(97, 175, 239, 0.38);
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #5c6370;
}
.dot.running {
  background: var(--od-green);
  box-shadow: 0 0 8px rgba(152, 195, 121, 0.6);
}
.dot.starting {
  background: var(--od-yellow);
  box-shadow: 0 0 8px rgba(229, 192, 123, 0.55);
  animation: dot-pulse 1.1s ease-in-out infinite;
}
.dot.error {
  background: var(--od-red);
  box-shadow: 0 0 8px rgba(224, 108, 117, 0.55);
  animation: dot-pulse 1.4s ease-in-out infinite;
}
@keyframes dot-pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.45; }
}
.row-main {
  flex: 1;
  min-width: 0;
}
.row-title {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.name {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--od-text-bright);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.row-sub {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  color: var(--od-text-dim);
  margin-top: 1px;
  white-space: nowrap;
  overflow: hidden;
  min-height: 0;
}
.row-sub:empty {
  display: none;
}
.proxies {
  color: var(--od-cyan);
}
.run-btn {
  width: 24px;
  height: 24px;
  padding: 0;
  border-radius: 50%;
  border: none;
  background: transparent;
  color: var(--od-text-dim);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  line-height: 1;
  flex-shrink: 0;
  opacity: 0;
  transition: opacity 0.12s, background 0.12s, color 0.12s;
}
.row:hover .run-btn,
.row:focus-within .run-btn,
.run-btn:focus-visible {
  opacity: 1;
}
.run-btn:hover {
  background: rgba(152, 195, 121, 0.16);
  color: var(--od-green);
}
.run-btn.stop:hover {
  background: rgba(224, 108, 117, 0.16);
  color: var(--od-red);
}
.run-btn:disabled {
  opacity: 0.4;
  cursor: wait;
}
.run-btn .material-symbols-outlined {
  font-size: 18px;
  line-height: 1;
  display: block;
  width: 18px;
  height: 18px;
}
.dir-dialog {
  width: min(360px, 70vw);
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 6px;
}
.foot {
  border-top: 1px solid var(--od-border);
  padding: 8px 12px;
}
.settings-link {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  border-radius: 10px;
  color: var(--od-text-dim);
  font-size: 13.5px;
  font-weight: 500;
}
.settings-link:hover {
  background: var(--od-bg-hover);
  color: var(--od-text-bright);
}
.settings-link.active {
  background: rgba(97, 175, 239, 0.14);
  color: var(--od-blue);
}
.settings-link .material-symbols-outlined {
  font-size: 19px;
}
.ctx-menu {
  position: fixed;
  z-index: 3000;
  min-width: 176px;
  padding: 5px;
  background: #262b34;
  border: 1px solid var(--od-border);
  border-radius: 10px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.5);
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.ctx-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 9px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--od-text);
  font-size: 13px;
  cursor: pointer;
  text-align: left;
  width: 100%;
}
.ctx-item:hover:not(:disabled) {
  background: var(--od-bg-hover);
  color: var(--od-text-bright);
}
.ctx-item:disabled {
  opacity: 0.45;
  cursor: default;
}
.ctx-item.danger:hover {
  background: rgba(224, 108, 117, 0.14);
  color: var(--od-red);
}
.ctx-item .material-symbols-outlined {
  font-size: 17px;
  color: var(--od-text-dim);
}
.ctx-item.danger .material-symbols-outlined {
  color: var(--od-red);
}
.ctx-item .ctx-check {
  margin-left: auto;
  color: var(--od-blue);
  font-size: 16px;
}
.ctx-sep {
  height: 1px;
  background: var(--od-border);
  margin: 4px 2px;
}
.ctx-label {
  padding: 5px 9px 3px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.05em;
  color: var(--od-text-dim);
  text-transform: uppercase;
}

@media (max-width: 860px) {
  .sidebar {
    position: fixed;
    left: 0;
    top: 0;
    bottom: 0;
    z-index: 60;
    width: min(320px, 84vw);
    padding-top: env(safe-area-inset-top);
    padding-bottom: env(safe-area-inset-bottom);
    transform: translateX(-100%);
    transition: transform 0.22s ease;
    box-shadow: 8px 0 32px rgba(0, 0, 0, 0.45);
  }
  .sidebar.mobile-open {
    transform: translateX(0);
  }
  .run-btn {
    opacity: 1;
  }
}
</style>
