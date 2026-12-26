<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { X, Copy, Check, RotateCcw } from "lucide-vue-next";
import type { Note } from "../../api/types";
import { showTime } from "./review";
const props = defineProps<{ mine: Note; other: Note; history: boolean }>();
const emit = defineEmits<{
  copy: [];
  close: [];
  merge: [value: { title: string; content: string }];
}>();
const dialog = ref<HTMLDialogElement>(),
  picks = ref<number[]>([]),
  offset = ref(0);
const pageSize = 60;
onMounted(() => dialog.value?.showModal());
const blocks = computed(() => {
  const side = (n: Note) => [n.title, ...n.content.split(/\n\n/)];
  const a = side(props.mine),
    b = side(props.other);
  return Array.from({ length: Math.max(a.length, b.length) }, (_, i) => [
    a[i],
    b[i],
  ]);
});
function toggle(i: number) {
  picks.value = picks.value.includes(i)
    ? picks.value.filter((k) => k !== i)
    : [...picks.value, i];
}
function merge(all = false) {
  if (all) {
    emit("merge", { title: props.other.title, content: props.other.content });
    return;
  }
  const [title, ...body] = blocks.value.map(
    (b, i) => b[picks.value.includes(i) ? 1 : 0],
  );
  emit("merge", {
    title,
    content: body.filter((p) => p !== undefined).join("\n\n"),
  });
}
</script>
<template>
  <dialog
    ref="dialog"
    class="rv-compare"
    aria-label="笔记版本对照"
    @cancel.prevent="emit('close')"
  >
    <header class="rv-header">
      <h2>{{ history ? "历史版本" : "另一窗口已更新此笔记" }}</h2>
      <button
        class="icon-button"
        aria-label="关闭版本对照"
        @click="emit('close')"
      >
        <X :size="16" />
      </button>
    </header>
    <div class="rv-columns">
      <strong>当前草稿</strong
      ><strong
        >{{ history ? "历史" : "已保存" }} ·
        {{ showTime(other.updatedAt) }}</strong
      >
    </div>
    <p class="muted small">
      点击右侧段落采纳，再次点击取消。合并后可继续编辑。
      <template v-if="blocks.length > pageSize">
        <button :disabled="!offset" @click="offset -= pageSize">上一页</button>
        {{ offset / pageSize + 1 }} / {{ Math.ceil(blocks.length / pageSize) }}
        <button
          :disabled="offset + pageSize >= blocks.length"
          @click="offset += pageSize"
        >
          下一页
        </button>
      </template>
    </p>
    <div class="rv-comparison" :key="offset">
      <div
        v-for="([a, b], i) in blocks.slice(offset, offset + pageSize)"
        :key="i"
        class="rv-columns"
        :class="{ changed: a !== b }"
      >
        <pre>{{ a ?? "此段为空" }}</pre>
        <button
          :disabled="a === b"
          :aria-label="'采纳' + (offset + i ? '段落 ' + (offset + i) : '标题')"
          :aria-pressed="picks.includes(offset + i)"
          @click="toggle(offset + i)"
        >
          <Check v-if="picks.includes(offset + i)" :size="14" />
          <pre>{{ b ?? "移除此段" }}</pre>
        </button>
      </div>
    </div>
    <footer>
      <button v-if="!history" aria-label="另存草稿副本" @click="emit('copy')">
        <Copy :size="14" />另存副本
      </button>
      <button aria-label="采用右侧全部内容" @click="merge(true)">
        <RotateCcw :size="14" />{{
          history ? "恢复至编辑器" : "使用已保存内容"
        }}
      </button>
      <button class="rv-write" @click="merge()">合并至草稿</button>
    </footer>
  </dialog>
</template>
<style scoped>
.rv-compare {
  width: min(740px, 94vw);
  height: min(580px, 88vh);
  margin: auto;
  overflow: hidden;
  background: var(--surface);
  color: var(--text);
  box-shadow: var(--shadow-dialog);
  padding: 16px;
  border: 1px solid var(--border);
  border-radius: 12px;
}
.rv-compare[open] {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.rv-compare::backdrop {
  background: rgb(0 0 0 / 26%);
}
.rv-compare .rv-header {
  margin: 0;
  justify-content: space-between;
}
.rv-columns {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  font-size: 12px;
}
.rv-comparison {
  overflow: auto;
  flex: 1;
}
.rv-columns pre {
  text-align: left;
  font: inherit;
  line-height: 1.7;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  padding: 6px;
}
.rv-columns button {
  opacity: 1;
  position: relative;
}
.rv-columns.changed pre {
  background: var(--secondary);
  border-radius: 4px;
}
.rv-columns button[aria-pressed="true"] pre {
  box-shadow: inset 0 0 0 1px var(--action-confirm);
  padding-right: 20px;
}
.rv-columns svg {
  position: absolute;
  right: 4px;
  top: 6px;
  color: var(--action-confirm);
}
.rv-columns + .rv-columns {
  margin-top: 6px;
}
footer {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 7px;
}
footer button {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 6px 9px;
  font-size: 12px;
}
</style>
