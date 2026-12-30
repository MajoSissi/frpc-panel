<script setup lang="ts">
import { ref, watch, computed } from 'vue'
import { api } from '../api'
import { usePanelStore } from '../store/panel'
import type { Instance } from '../types'

const props = defineProps<{
  open: boolean
  instance?: Instance | null
  defaultGroupId?: number
}>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved', inst: Instance): void }>()

const store = usePanelStore()
const dialog = ref<HTMLElement & { show: () => void; close: () => void }>()
const name = ref('')
const groupId = ref(0)
const loading = ref(false)
const error = ref('')

const isEdit = computed(() => !!props.instance)

watch(
  () => props.open,
  (v) => {
    const el = dialog.value
    if (!el) return
    if (v) {
      error.value = ''
      name.value = props.instance?.name ?? ''
      groupId.value = props.instance?.groupId ?? props.defaultGroupId ?? 0
      el.show()
    } else {
      el.close()
    }
  },
)

async function save() {
  const n = name.value.trim()
  if (!n) {
    error.value = '请输入实例名称'
    return
  }
  loading.value = true
  error.value = ''
  try {
    let inst: Instance
    if (props.instance) {
      inst = await api.updateInstance(props.instance.id, {
        name: n,
        groupId: Number(groupId.value),
      })
    } else {
      inst = await api.createInstance({
        name: n,
        groupId: Number(groupId.value),
      })
    }
    emit('saved', inst)
    emit('close')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <md-dialog ref="dialog" @closed="emit('close')">
    <div slot="headline">{{ isEdit ? '编辑实例' : '新建实例' }}</div>
    <div slot="content" class="form">
      <md-outlined-text-field
        label="实例名称"
        :value="name"
        @input="name = ($event.target as HTMLInputElement).value"
      ></md-outlined-text-field>
      <md-outlined-select label="目录" :value="String(groupId)" @change="groupId = Number(($event.target as any).value)">
        <md-select-option value="0"><div slot="headline">未分类</div></md-select-option>
        <md-select-option v-for="g in store.groups" :key="g.id" :value="String(g.id)">
          <div slot="headline">{{ g.name }}</div>
        </md-select-option>
      </md-outlined-select>
      <p v-if="error" class="err">{{ error }}</p>
    </div>
    <div slot="actions">
      <md-text-button @click="emit('close')">取消</md-text-button>
      <md-filled-button :disabled="loading" @click="save">{{ isEdit ? '保存' : '创建' }}</md-filled-button>
    </div>
  </md-dialog>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 360px;
  padding-top: 6px;
}
.err {
  color: var(--od-red);
  font-size: 13px;
  margin: 0;
}
</style>
