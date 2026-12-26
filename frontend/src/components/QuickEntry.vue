<script setup lang="ts">
import { ref, onMounted } from "vue";
import { PenLine, Link2, X } from "lucide-vue-next";
import InlineTitle from "./InlineTitle.vue";
import { type CaptureInput } from "../composables/capture";
import { useTodo } from "../stores/todo";
import { dayString } from "../api/types";
defineProps<{ payload: CaptureInput }>();
const emit = defineEmits<{ done: [id?: string] }>();
const s = useTodo(),
  dialog = ref<HTMLDialogElement>(),
  entry = ref<InstanceType<typeof InlineTitle>>();
onMounted(() => dialog.value?.showModal());
</script>
<template>
  <dialog
    ref="dialog"
    class="quick-entry"
    aria-label="快速记录"
    @keydown.stop
    @cancel.prevent="entry?.cancel()"
  >
    <header>
      <strong><PenLine :size="14" />快速记录</strong
      ><button
        aria-label="取消快速记录"
        class="icon-button"
        @click="entry?.cancel()"
      >
        <X :size="15" />
      </button>
    </header>
    <div class="quick-content">
      <InlineTitle
        ref="entry"
        :date="dayString(new Date())"
        :quick="payload"
        @done="emit('done', $event)"
      />
      <details v-if="payload.text">
        <summary data-tip="查看保存在任务描述中的选中文字">
          已附上选中文字
        </summary>
        <p>{{ payload.text }}</p>
      </details>
      <small v-if="payload.sourceUrl"
        ><Link2 :size="12" /><span>{{ payload.sourceUrl }}</span></small
      >
      <p v-if="s.error" role="alert">{{ s.error }}</p>
    </div>
    <footer>
      <button class="button" :disabled="s.saving" @click="entry?.cancel()">
        取消
      </button>
      <button
        class="button primary"
        :disabled="s.saving"
        @click="entry?.commit()"
      >
        保存任务
      </button>
    </footer>
  </dialog>
</template>
<style scoped>
.quick-entry {
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 12px;
  margin: auto;
  padding: 0;
  width: min(440px, calc(100vw - 24px));
  max-height: calc(100vh - 24px);
  box-shadow: 0 12px 35px #0002;
  overflow: auto;
}
.quick-entry header,
.quick-entry strong,
.quick-entry footer,
.quick-entry small {
  display: flex;
  align-items: center;
  gap: 6px;
}
.quick-entry header {
  padding: 9px 12px;
  justify-content: space-between;
  border-bottom: 1px solid var(--border);
}
.quick-entry strong {
  font-size: 13px;
}
.quick-entry footer {
  justify-content: flex-end;
  padding: 8px 12px;
  border-top: 1px solid var(--border);
}
.quick-content {
  background: var(--secondary);
  padding: 14px 12px;
}
.quick-entry details,
.quick-entry small {
  font-size: 11px;
  color: var(--muted);
  margin-top: 9px;
}
.quick-entry summary {
  cursor: pointer;
}
.quick-entry details p {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 110px;
  overflow: auto;
  user-select: text;
}
.quick-entry small span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex: 1;
}
</style>
