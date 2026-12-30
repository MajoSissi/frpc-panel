<script setup lang="ts">
import { ref, watch } from 'vue'

const props = defineProps<{
  open: boolean
  title: string
  message: string
  confirmText?: string
  danger?: boolean
}>()
const emit = defineEmits<{
  (e: 'confirm'): void
  (e: 'cancel'): void
}>()

const dialog = ref<HTMLElement & { show: () => void; close: () => void }>()

watch(
  () => props.open,
  (v) => {
    const el = dialog.value
    if (!el) return
    if (v) el.show()
    else el.close()
  },
)
</script>

<template>
  <md-dialog ref="dialog" @closed="emit('cancel')">
    <div slot="headline">{{ title }}</div>
    <div slot="content" class="content">{{ message }}</div>
    <div slot="actions">
      <md-text-button @click="emit('cancel')">取消</md-text-button>
      <md-filled-button
        v-if="danger"
        style="--md-filled-button-container-color: #93000a"
        @click="emit('confirm')"
      >
        {{ confirmText || '确定' }}
      </md-filled-button>
      <md-filled-button v-else @click="emit('confirm')">{{ confirmText || '确定' }}</md-filled-button>
    </div>
  </md-dialog>
</template>

<style scoped>
.content {
  max-width: 400px;
  color: var(--md-sys-color-on-surface-variant);
  line-height: 1.6;
}
</style>
