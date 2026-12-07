<template>
  <div v-if="visible" class="onboarding-guide">
    <header>
      <span class="logo" aria-hidden="true">📚</span>
      <h1>欢迎使用 H-Reader</h1>
      <p>选择书库，开始阅读。</p>
    </header>
    <section class="settings" aria-label="打开书库">
      <h2>打开书库</h2>
      <button type="button" :disabled="busy" @click="$emit('open-folder')">打开文件夹</button>
    </section>
    <section class="settings" aria-label="可选的 AI 模型设置">
      <div>
        <h2>配置 AI 模型（可选）</h2>
        <p>{{ hasApiKey ? '已配置 AI 模型。' : '阅读、离线查词和笔记无需配置 AI。' }}</p>
      </div>
      <button type="button" @click="$emit('settings-opened')">打开设置</button>
    </section>
  </div>
  <slot v-else />
</template>

<script setup>
defineProps({ visible: Boolean, hasApiKey: Boolean, busy: Boolean });
defineEmits(['settings-opened', 'open-folder']);
</script>

<style scoped>
.onboarding-guide { max-width: 680px; margin: 24px auto; }
header { margin-bottom: 30px; text-align: center; }
.logo { font-size: 52px; line-height: 1.2; }
h1 { margin: 8px 0; font-size: 32px; }
h2 { margin: 0; font-size: 16px; }
p { margin: 8px 0 0; color: var(--text-secondary); }
.settings {
  margin-top: 24px;
  padding: 14px 16px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--header-bg);
}
button {
  padding: 6px 12px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-color);
  color: var(--text-primary);
  font: inherit;
  cursor: pointer;
}
button:disabled {
  background: var(--bg-color);
  color: var(--text-secondary);
  opacity: 0.55;
  cursor: default;
}
</style>
