<script setup lang="ts">
import { ref } from "vue";
import { Bell, Check, PenLine } from "lucide-vue-next";
const checked = ref(false),
  text = ref("准备本周复盘");
</script>
<template>
  <section class="preference-preview">
    <small>清单预览 · 试着勾选或输入文字</small>
    <div class="sample">
      <button
        v-complete="checked"
        type="button"
        class="sample-check"
        :aria-pressed="checked"
        aria-label="预览完成动效"
        @click="checked = !checked"
      >
        <Check v-if="checked" :size="12" />
      </button>
      <label
        ><input
          v-sparks
          v-model="text"
          aria-label="预览清单字号和输入效果"
          :class="{ finished: checked }"
          maxlength="120"
        /><small>今天 15:00 · 重要</small></label
      >
      <Bell :size="14" aria-hidden="true" /><PenLine
        :size="14"
        aria-hidden="true"
      />
    </div>
  </section>
</template>
<style scoped>
.preference-preview {
  border: 1px solid var(--border);
  padding: 9px 12px 3px;
  background: var(--inset);
  border-radius: 8px;
  margin: 12px 0;
  text-align: left;
}
.preference-preview small {
  font-size: 11px;
  color: var(--muted);
}
.sample {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--icon);
  padding-block: 6px;
}
.sample label {
  display: grid;
  flex: 1;
  min-width: 0;
  text-align: left;
}
.preference-preview .sample input {
  min-width: 0;
  background: transparent;
  padding: 0;
  box-shadow: none !important;
  border: 0 !important;
  color: var(--text);
  font-size: var(--reading-size, 13px);
}
.sample input.finished {
  color: var(--quiet);
  text-decoration: line-through;
}
.sample small {
  font-size: calc(var(--reading-size, 13px) - 2px);
}
.sample-check {
  width: 16px;
  height: 16px;
  display: grid;
  place-items: center;
  border: 1px solid var(--border-strong);
  border-radius: 5px;
}
.sample-check[aria-pressed="true"] {
  color: var(--surface);
  background: var(--accent);
}
:root[data-density="standard"] .sample {
  padding-block: 9px;
}
:root[data-density="relaxed"] .sample {
  padding-block: 13px;
}
</style>
