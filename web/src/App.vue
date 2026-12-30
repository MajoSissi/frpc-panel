<script setup lang="ts">
import { onMounted, onBeforeUnmount } from 'vue'
import { RouterView } from 'vue-router'
import { usePanelStore } from './store/panel'
import InstanceSidebar from './components/InstanceSidebar.vue'
import '@material/web/button/filled-button.js'
import '@material/web/button/filled-tonal-button.js'
import '@material/web/button/outlined-button.js'
import '@material/web/button/text-button.js'
import '@material/web/iconbutton/icon-button.js'
import '@material/web/textfield/outlined-text-field.js'
import '@material/web/select/outlined-select.js'
import '@material/web/select/select-option.js'
import '@material/web/dialog/dialog.js'
import '@material/web/switch/switch.js'
import '@material/web/icon/icon.js'

const store = usePanelStore()

let timer: number | undefined
onMounted(() => {
  timer = window.setInterval(() => {
    if (document.hidden) return
    store.pollInstances()
  }, 2000)
})
onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div class="shell">
    <InstanceSidebar />

    <main class="content">
      <RouterView />
    </main>

    <transition name="toast">
      <div v-if="store.toast" class="toast" :class="store.toast.kind">
        {{ store.toast.text }}
      </div>
    </transition>
  </div>
</template>

<style scoped>
.shell {
  display: flex;
  height: 100vh;
  background: var(--od-bg);
}

.content {
  flex: 1;
  min-width: 0;
  height: 100vh;
  overflow: auto;
  background:
    radial-gradient(1200px 400px at 85% -10%, rgba(97, 175, 239, 0.07), transparent 60%),
    var(--od-bg);
}

.toast {
  position: fixed;
  left: 50%;
  bottom: 28px;
  transform: translateX(-50%);
  background: #3a3f4b;
  color: var(--od-text-bright);
  padding: 10px 18px;
  border-radius: 12px;
  font-size: 13px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
  border: 1px solid var(--od-border);
  z-index: 9999;
  max-width: 60vw;
}
.toast.error {
  background: #5a2327;
  border-color: #e06c75;
  color: #ffd7da;
}
.toast.success {
  background: #23402a;
  border-color: #98c379;
  color: #d9f2c9;
}
.toast-enter-active,
.toast-leave-active {
  transition: opacity 0.2s, transform 0.2s;
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translate(-50%, 8px);
}
</style>
