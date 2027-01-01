<script setup lang="ts">
</script>

<template>
  <div class="empty-detail">
    <div class="icon-wrap">
      <span class="material-symbols-outlined">dns</span>
    </div>
    <h2>选择一个实例</h2>
    <p>从左侧列表中选择一个 frpc 实例，查看或编辑它的配置和日志。</p>
    <p class="tip">将鼠标移到左侧目录上点击 +，或右键目录选择「新建实例」。</p>
  </div>
</template>

<style scoped>
.empty-detail {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 32px;
  color: var(--od-text-dim);
}
.icon-wrap {
  width: 72px;
  height: 72px;
  border-radius: 22px;
  background: var(--od-bg-deep);
  border: 1px solid var(--od-border);
  display: grid;
  place-items: center;
  margin-bottom: 18px;
}
.icon-wrap .material-symbols-outlined {
  font-size: 34px;
  color: #4b5263;
}
h2 {
  margin: 0 0 8px;
  font-size: 17px;
  font-weight: 600;
  color: var(--od-text-bright);
}
p {
  margin: 0;
  font-size: 13px;
  line-height: 1.7;
}
.tip {
  margin-top: 6px;
  color: #5c6370;
}

@media (max-width: 860px) {
  .empty-detail {
    padding: calc(54px + env(safe-area-inset-top)) 16px 24px;
  }
}
</style>
