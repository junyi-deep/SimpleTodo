<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from "vue";
import {
  ArrowUp,
  ArrowDown,
  Trash2,
  Plus,
  GitMerge,
  ChevronLeft,
  ChevronRight,
  X,
  ArrowUpRight,
} from "lucide-vue-next";
import { registerEditorGuard } from "../composables/editorGuard";
import { api, confirmAction } from "../api";
import { useTodo } from "../stores/todo";
import type { Tag, Task } from "../api/types";
import type { NoteLink } from "./review/review";
import { showTime } from "./review/review";
import CustomSelect from "./CustomSelect.vue";
import TaskEditor from "./TaskEditor.vue";
import { tagColors, tagStyle } from "../composables/tags";

type Usage = {
  id: string;
  tasks: number;
  records: number;
  notes: number;
  last: number;
};
type Merge = {
  source: string;
  target: string;
  revision: string;
  tasks: number;
  records: number;
  notes: number;
  templates: number;
  filters: number;
  history: number;
};
const s = useTodo(),
  tags = ref<Tag[]>([]),
  name = ref(""),
  busy = ref(false),
  error = ref("");
const stats = ref<Record<string, Usage>>({}),
  unusedOnly = ref(false),
  source = ref(""),
  target = ref(""),
  merge = ref<Merge>();
const viewing = ref(""),
  tasks = ref<NoteLink[]>([]),
  offset = ref(0),
  editor = ref<Task | null>(null);
let initial = "",
  loaded = false,
  expected: Tag[] = [],
  tick = 0;
const conflict = ref(false);
const state = () => JSON.stringify([tags.value, name.value]);
const release = registerEditorGuard(
  () => loaded && state() !== initial,
  async () =>
    !busy.value &&
    (!loaded ||
      state() === initial ||
      (await confirmAction("放弃未保存的标签设置？"))),
);
onUnmounted(release);
onMounted(load);
async function counts() {
  const values = await api<Usage[]>("TagUsage");
  stats.value = Object.fromEntries(values.map((x) => [x.id, x]));
}
async function load() {
  try {
    const data = await api<Tag[]>("Tags");
    expected = data;
    tags.value = structuredClone(data);
    error.value = "";
    conflict.value = false;
    await counts();
    initial = state();
    loaded = true;
  } catch (e) {
    error.value = String(e);
  }
}
const unused = computed(() =>
  tags.value.filter(
    (t) => !stats.value[t.id]?.tasks && !stats.value[t.id]?.notes,
  ),
);
const catalog = computed(() =>
  tags.value
    .map((t, i) => ({ tag: t, i }))
    .filter(
      ({ tag }) =>
        !unusedOnly.value || unused.value.some((t) => t.id === tag.id),
    ),
);
async function save() {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await api("SaveTagsIfCurrent", tags.value, expected);
    await s.metadata();
    await load();
    s.inform("标签已保存");
  } catch (e) {
    conflict.value = String(e).includes("CONFLICT");
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function reload() {
  if (
    !(await confirmAction("重新加载会放弃当前标签设置的未保存修改，继续吗？"))
  )
    return;
  name.value = "";
  source.value = target.value = viewing.value = "";
  await load();
}
function shift(i: number, d: number) {
  const a = [...tags.value];
  [a[i], a[i + d]] = [a[i + d], a[i]];
  tags.value = a;
}
async function remove(i: number) {
  const name = tags.value[i].name;
  if (await confirmAction("删除标签“" + name + "”？关联任务与笔记会保留。")) {
    tags.value.splice(i, 1);
    await save();
  }
}
async function add() {
  if (!name.value.trim()) return;
  tags.value.push({
    id: crypto.randomUUID(),
    name: name.value.trim(),
    order: tags.value.length,
    color: tagColors[0].value,
  });
  name.value = "";
  await save();
}
async function prepare(id: string) {
  if (initial !== state()) {
    error.value = "请先保存未提交的更改，再合并标签";
    return;
  }
  error.value = "";
  source.value = id;
  target.value = "";
  viewing.value = "";
  merge.value = undefined;
}
watch(target, async (id) => {
  merge.value = undefined;
  if (!id || !source.value) return;
  const seq = ++tick;
  try {
    const p = await api<Merge>(
      "MergeTag",
      { source: source.value, target: id },
      false,
    );
    if (seq === tick && id === target.value && p.source === source.value)
      merge.value = p;
  } catch (e) {
    error.value = String(e);
  }
});
async function apply() {
  if (!merge.value || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await api("MergeTag", merge.value, true);
    await s.metadata();
    source.value = "";
    target.value = "";
    merge.value = undefined;
    await load();
    s.inform("标签已合并");
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function showTasks(id: string, page = 0) {
  const seq = ++tick;
  tasks.value = [];
  viewing.value = id;
  source.value = "";
  target.value = "";
  offset.value = page;
  try {
    const items = await api<NoteLink[]>("TagTasks", id, page);
    if (seq === tick) tasks.value = items;
  } catch (e) {
    error.value = String(e);
  }
}
async function edit(item: NoteLink) {
  try {
    const tree = await api<Task[]>("ReadTree", item.rootId);
    s.snapshot.tasks = [
      ...s.snapshot.tasks.filter((n) => n.rootId !== item.rootId),
      ...tree,
    ];
    const t = tree.find((n) => n.id === item.id);
    if (!t) throw new Error("任务已移除，请刷新后重试");
    editor.value = t;
  } catch (e) {
    error.value = String(e);
  }
}
async function closeEditor() {
  editor.value = null;
  try {
    await counts();
    await showTasks(viewing.value, offset.value);
  } catch (e) {
    error.value = String(e);
  }
}
</script>
<template>
  <section class="tag-settings">
    <h2>任务标签</h2>
    <div class="tag-management">
      <span>按任务统计，跨日记录只计一次。</span
      ><label
        ><input
          type="checkbox"
          v-model="unusedOnly"
          :disabled="busy || !!source"
        />仅未使用（{{ unused.length }}）</label
      >
    </div>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <button v-if="conflict" class="button" @click="reload">重新加载标签</button>
    <article v-for="{ tag, i } in catalog" :key="tag.id" class="tag-entry">
      <div class="tag-setting-row">
        <span
          class="tag-color-preview"
          :style="tagStyle(tag)"
          aria-hidden="true"
        />
        <input
          v-model="tag.name"
          :disabled="busy || !!source"
          :aria-label="'标签名称 ' + (i + 1)"
          maxlength="40"
        />
        <CustomSelect
          v-model="tag.color"
          :aria-label="'标签颜色 ' + (i + 1)"
          :disabled="busy || !!source"
          ><option v-for="c in tagColors" :key="c.value" :value="c.value">
            {{ c.name }}
          </option></CustomSelect
        >
        <button
          class="icon-button"
          aria-label="上移标签"
          :title="'上移 ' + tag.name"
          :disabled="!i || busy || !!source || unusedOnly"
          @click="shift(i, -1)"
        >
          <ArrowUp :size="14" />
        </button>
        <button
          class="icon-button"
          aria-label="下移标签"
          :title="'下移 ' + tag.name"
          :disabled="i === tags.length - 1 || busy || !!source || unusedOnly"
          @click="shift(i, 1)"
        >
          <ArrowDown :size="14" />
        </button>
        <button
          class="icon-button"
          :aria-label="'合并标签 ' + tag.name"
          :disabled="busy || tags.length < 2"
          @click="prepare(tag.id)"
        >
          <GitMerge :size="14" />
        </button>
        <button
          class="icon-button"
          aria-label="删除标签"
          :title="'删除 ' + tag.name"
          :disabled="busy || !!source"
          @click="remove(i)"
        >
          <Trash2 :size="14" />
        </button>
      </div>
      <div v-if="stats[tag.id]" class="tag-metrics">
        <button
          :aria-label="'查看 ' + tag.name + ' 的关联任务'"
          :disabled="!stats[tag.id].tasks || busy"
          @click="showTasks(tag.id)"
        >
          {{ stats[tag.id].tasks }} 项任务<ArrowUpRight :size="12" />
        </button>
        <span>{{ stats[tag.id].notes }} 篇笔记</span
        ><span>{{
          stats[tag.id].last
            ? "最近使用 " + showTime(stats[tag.id].last)
            : "尚未使用"
        }}</span>
      </div>
      <div v-if="source === tag.id" class="tag-box">
        <div class="tag-line">
          合并到
          <CustomSelect
            v-model="target"
            aria-label="合并到标签"
            :disabled="busy"
            searchable
            ><option value="">选择目标</option>
            <option
              v-for="t in tags.filter((t) => t.id !== source)"
              :key="t.id"
              :value="t.id"
            >
              {{ t.name }}
            </option></CustomSelect
          >
          <button
            class="icon-button"
            aria-label="取消合并"
            :disabled="busy"
            @click="
              source = '';
              target = '';
            "
          >
            <X :size="14" />
          </button>
        </div>
        <template v-if="merge">
          <p>
            影响 {{ merge.tasks }} 项任务（{{ merge.records }} 条日期记录）、{{
              merge.notes
            }}
            篇笔记、{{ merge.filters }} 个筛选、{{ merge.templates }} 个模板及
            {{ merge.history }} 条历史记录。
          </p>
          <p>将移除“{{ tag.name }}”，重复引用会去重。不能直接撤销。</p>
          <button class="button primary" :disabled="busy" @click="apply">
            确认合并
          </button>
        </template>
      </div>
      <div v-if="viewing === tag.id" class="tag-box">
        <div class="tag-line">
          关联任务<button
            class="icon-button"
            aria-label="关闭关联任务"
            @click="viewing = ''"
          >
            <X :size="14" />
          </button>
        </div>
        <button
          class="tag-result"
          v-for="item in tasks"
          :key="item.id"
          @click="edit(item)"
        >
          <span>{{ item.title }}</span
          ><small>{{ item.date || "未排期" }}</small>
        </button>
        <div class="tag-line" v-if="stats[tag.id]?.tasks > 40">
          <button
            class="icon-button"
            aria-label="上一页关联任务"
            :disabled="!offset"
            @click="showTasks(tag.id, offset - 40)"
          >
            <ChevronLeft :size="14" />
          </button>
          {{ offset + 1 }} – {{ offset + tasks.length }} /
          {{ stats[tag.id].tasks }}
          <button
            class="icon-button"
            aria-label="下一页关联任务"
            :disabled="offset + 40 >= stats[tag.id].tasks"
            @click="showTasks(tag.id, offset + 40)"
          >
            <ChevronRight :size="14" />
          </button>
        </div>
      </div>
    </article>
    <p v-if="!catalog.length" class="muted small">没有符合条件的标签</p>
    <div class="inline-actions">
      <input
        v-model="name"
        :disabled="busy || !!source"
        aria-label="新标签名称"
        placeholder="新标签"
        maxlength="40"
        @keydown.enter.prevent="!$event.isComposing && add()"
      />
      <button
        class="icon-button"
        :disabled="busy || !name.trim() || !!source"
        aria-label="新增标签"
        @click="add"
      >
        <Plus :size="16" />
      </button>
    </div>
    <button class="button primary" :disabled="busy || !!source" @click="save">
      保存标签与顺序
    </button>
    <TaskEditor v-if="editor" :task="editor" @close="closeEditor" />
  </section>
</template>
<style scoped>
.tag-settings {
  container-type: inline-size;
}
.tag-management,
.tag-management label,
.tag-metrics,
.tag-metrics button,
.tag-line,
.tag-result {
  display: flex;
  align-items: center;
  gap: 6px;
}
.tag-management,
.tag-metrics {
  font-size: 0.79rem;
  flex-wrap: wrap;
  color: var(--muted);
}
.tag-management {
  justify-content: space-between;
  margin-bottom: 12px;
}
.tag-entry {
  padding: 8px 0;
  border-bottom: 1px solid var(--border-subtle);
}
.tag-settings .tag-setting-row {
  gap: 3px;
  margin: 0;
}
.tag-settings .tag-setting-row input {
  width: 64px;
  font-size: 0.88rem;
}
.tag-settings .icon-button {
  width: 24px;
  height: 25px;
  flex-shrink: 0;
}
.tag-settings .tag-color-preview {
  margin-right: 4px;
  flex: 0 0 11px;
  height: 11px;
}
.tag-settings .tag-metrics {
  padding-left: 17px;
  margin-top: 4px;
  column-gap: 10px;
}
.tag-metrics button:not(:disabled) {
  color: var(--action-edit);
}
.tag-metrics button:hover {
  text-decoration: underline;
}
.tag-box {
  display: grid;
  gap: 7px;
  font-size: 0.83rem;
  padding: 8px;
  margin-top: 5px;
  background: var(--inset);
  border-radius: 6px;
  overflow-wrap: anywhere;
}
.tag-line,
.tag-result {
  justify-content: space-between;
}
.tag-result {
  padding: 4px;
  border-radius: 4px;
  background: var(--surface);
  text-align: left;
}
.tag-result:hover {
  background: var(--secondary);
}
.tag-result span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tag-result small {
  white-space: nowrap;
  color: var(--muted);
}
.tag-box .button {
  justify-self: end;
}
.tag-box .custom-select {
  max-width: 70%;
}
.tag-box :deep(.select-trigger span) {
  overflow: hidden;
  text-overflow: ellipsis;
}
@container (max-width:310px) {
  .tag-settings .tag-setting-row {
    flex-wrap: wrap;
  }
  .tag-settings .tag-setting-row input {
    flex-basis: calc(100% - 108px);
  }
  .tag-settings .tag-setting-row button:first-of-type {
    margin-left: auto;
  }
}
</style>
