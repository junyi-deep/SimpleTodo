<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from "vue";
import { BookmarkPlus, Check, Pin, PinOff, X } from "lucide-vue-next";
import { api, confirmAction } from "../api";
import type { TaskFilter } from "../api/types";
import { useTodo } from "../stores/todo";

type SavedView = { id: string; kind: "filter"; title: string; data: string };
type StoredFilter = TaskFilter & { pinned?: boolean; view?: string };
const emit = defineEmits<{ apply: [text: string] }>();
const s = useTodo();
const items = ref<SavedView[]>([]),
  input = ref<HTMLInputElement>(),
  name = ref(""),
  editing = ref(false),
  busy = ref(false),
  error = ref("");
function parse(raw: string): StoredFilter | undefined {
  try {
    const f = JSON.parse(raw);
    if (
      Array.isArray(f.tags) &&
      Array.isArray(f.exclude) &&
      typeof f.text === "string"
    )
      return f;
  } catch {}
}
const views = computed(() =>
  items.value
    .flatMap((item) => {
      const f = parse(item.data);
      if (!f || (f.view && f.view !== s.view)) return [];
      return [{ item, f }];
    })
    .sort((a, b) => Number(!!b.f.pinned) - Number(!!a.f.pinned)),
);
async function load() {
  try {
    items.value = await api("Collections", "filter");
  } catch (e) {
    error.value = String(e);
  }
}
onMounted(load);
async function start() {
  editing.value = true;
  error.value = "";
  await nextTick();
  input.value?.focus();
}
async function change(item?: SavedView, remove = false) {
  if (busy.value) return;
  if (
    remove &&
    !(await confirmAction("移除已存筛选“" + item?.title + "”？任务会保留。"))
  )
    return;
  const title = name.value.trim();
  if (!item && (!title || !s.query.filter)) return;
  if (!item && views.value.some((v) => v.item.title === title)) {
    error.value = "请换一个视图名称";
    return;
  }
  busy.value = true;
  error.value = "";
  try {
    if (remove && item) {
      await api("RemoveCollection", item.id);
    } else {
      const f = item
        ? parse(item.data)
        : { ...s.query.filter, view: s.view, pinned: false };
      if (!f) return;
      f.pinned = !f.pinned;
      await api("SaveCollection", {
        id: item?.id || "",
        kind: "filter",
        title: item?.title || title,
        data: JSON.stringify(f),
      });
    }
    if (!item) {
      name.value = "";
      editing.value = false;
    }
    await load();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function apply(f: StoredFilter) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    const ids = new Set(s.tags.map((t) => t.id));
    const available = (id: string) => ids.has(id);
    s.showAll = false;
    s.scheduleFilter = f.schedule;
    s.waitingFilter =
      s.view === "day" && f.waiting === "active" ? "" : f.waiting;
    s.tagMode = f.mode;
    s.excludeTags = f.exclude.filter(available);
    s.searchText = f.text;
    await s.setFilter("Completed", !f.hideCompleted);
    await s.setTagFilters(f.tags.filter(available));
    emit("apply", f.text);
    await s.load();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <section class="saved-views" aria-label="常用视图">
    <div v-if="editing" class="saved-filter-name">
      <input
        ref="input"
        v-model="name"
        placeholder="视图名称"
        aria-label="视图名称"
        maxlength="80"
        @keydown.enter.stop.prevent="!$event.isComposing && change()"
        @keydown.esc.stop.prevent="editing = false"
      />
      <button
        class="icon-button"
        aria-label="保存并固定筛选"
        :disabled="!name.trim() || busy"
        @click="change()"
      >
        <Check :size="14" />
      </button>
      <button
        class="icon-button"
        aria-label="取消保存筛选"
        @click="editing = false"
      >
        <X :size="14" />
      </button>
    </div>
    <button
      v-else
      class="saved-filter-add"
      aria-label="保存当前筛选为视图"
      @click="start"
    >
      <BookmarkPlus :size="14" />保存当前筛选
    </button>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <div v-if="views.length" class="saved-filter-list">
      <div v-for="{ item, f } in views" :key="item.id" class="saved-filter-row">
        <button
          class="saved-filter-title"
          :title="'应用筛选 ' + item.title"
          :disabled="busy"
          @click="apply(f)"
        >
          {{ item.title }}
        </button>
        <button
          class="icon-button"
          :aria-label="(f.pinned ? '取消固定 ' : '固定 ') + item.title"
          :aria-pressed="!!f.pinned"
          :disabled="busy"
          @click="change(item)"
        >
          <Pin v-if="f.pinned" :size="12" /><PinOff v-else :size="12" />
        </button>
        <button
          class="icon-button"
          :aria-label="'移除筛选 ' + item.title"
          :disabled="busy"
          @click="change(item, true)"
        >
          <X :size="13" />
        </button>
      </div>
    </div>
  </section>
</template>
<style scoped>
.saved-views {
  border-top: 1px solid var(--border-subtle);
  margin-top: 6px;
  padding-top: 6px;
  font-size: 0.84rem;
}
.saved-filter-name,
.saved-filter-row,
.saved-filter-add {
  display: flex;
  align-items: center;
  gap: 4px;
}
.saved-views .saved-filter-add,
.saved-views .saved-filter-title {
  padding: 5px 6px;
  color: var(--muted);
  width: 100%;
  justify-content: flex-start;
  text-align: left;
  border-radius: 4px;
}
.saved-views .saved-filter-add:hover,
.saved-views .saved-filter-title:hover {
  color: var(--text);
  background: var(--secondary);
}
.saved-views .saved-filter-title {
  min-width: 0;
  flex: 1;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--text);
}
.saved-views .saved-filter-name input {
  min-width: 0;
  flex: 1;
  height: 26px;
  width: auto;
  padding: 3px 6px;
}
.saved-views .icon-button {
  width: 21px;
  height: 23px;
}
.saved-views .icon-button[aria-pressed="true"] {
  color: var(--text);
  background: var(--secondary);
}
.saved-filter-list {
  overflow: auto;
  max-height: 112px;
  overscroll-behavior: contain;
}
</style>
