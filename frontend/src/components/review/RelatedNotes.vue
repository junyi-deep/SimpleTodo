<script setup lang="ts">
import { onUnmounted, ref, watch } from "vue";
import { NotebookPen, ArrowUpRight } from "lucide-vue-next";
import { api, listen, previewMode } from "../../api";
import type { Task } from "../../api/types";
import type { NotePage } from "./review";
const props = defineProps<{ task: Task }>();
const notes = ref<NotePage>({ items: [], total: 0 }),
  error = ref("");
const offset = ref(0);
let rev = 0;
async function update() {
  const seq = ++rev;
  try {
    const result = await api<NotePage>("NoteList", {
      logicalId: props.task.logicalId || props.task.id,
      offset: offset.value,
    });
    if (rev === seq) notes.value = result;
  } catch (e) {
    if (rev === seq) error.value = String(e);
  }
}
watch([() => props.task.id, offset], update, { immediate: true });
const dispose = listen("todo:changed", update);
onUnmounted(() => {
  void dispose.then((stop) => stop());
});
async function open(id: string) {
  try {
    if (previewMode) {
      const url = new URL(location.href);
      url.searchParams.set("window", "review");
      url.searchParams.set("noteId", id);
      window.open(url.href, "_blank", "noopener,noreferrer");
    } else await api("OpenReviewNote", id);
  } catch (e) {
    error.value = String(e);
  }
}
</script>
<template>
  <section v-if="notes.total || error" class="linked-notes">
    <p><NotebookPen :size="13" />相关笔记 · {{ notes.total }}</p>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <button
      v-for="n in notes.items"
      :key="n.id"
      type="button"
      :aria-label="'打开关联笔记 ' + n.title"
      @click="open(n.id)"
    >
      <span>{{ n.title }}</span
      ><ArrowUpRight :size="13" />
    </button>
    <button v-if="offset > 0" type="button" @click="offset -= 40">
      上一页
    </button>
    <button
      v-if="offset + 40 < notes.total"
      type="button"
      @click="offset += 40"
    >
      下一页
    </button>
  </section>
</template>
<style scoped>
.linked-notes {
  display: grid;
  gap: 3px;
  font-size: 12px;
}
p,
button {
  display: flex;
  align-items: center;
  gap: 6px;
  text-align: left;
  color: var(--muted);
}
button {
  padding: 4px 6px;
  border-radius: 5px;
  color: var(--text);
  justify-content: space-between;
}
button:hover {
  background: var(--secondary);
}
span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
