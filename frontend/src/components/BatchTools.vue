<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from "vue";
import {
  CalendarClock,
  Tags,
  X,
  ArrowRight,
  Search,
  RotateCcw,
} from "lucide-vue-next";
import { api } from "../api";
import { dayString, shiftDay } from "../api/types";
import { useTodo } from "../stores/todo";
import { tagStyle } from "../composables/tags";

interface Impact {
  count: number;
  blocked: boolean;
  lines: {
    id: string;
    title: string;
    from: string;
    to: string;
    end: string;
    children: number;
    independent: number;
    reminders: number;
    blocks: number;
    warnings: string[];
  }[];
}
type Mode = "date" | "shift" | "tags";
const s = useTodo();
const dialog = ref<HTMLDialogElement>(),
  mode = ref<Mode>("tags"),
  target = ref(""),
  days = ref(1),
  active = ref(false),
  busy = ref(false);
const changes = ref<Record<string, boolean>>({}),
  search = ref(""),
  selected = ref<string[]>([]),
  revision = ref(""),
  error = ref("");
const impact = ref<Impact>(),
  source = ref<HTMLElement>();
const tags = computed(() =>
  s.tags
    .filter((t) =>
      t.name.toLocaleLowerCase().includes(search.value.toLocaleLowerCase()),
    )
    .map((tag) => {
      const count = selected.value.reduce(
        (n, id) => n + (s.taskMap.get(id)?.tagIds?.includes(tag.id) ? 1 : 0),
        0,
      );
      return {
        ...tag,
        count,
        mixed:
          count > 0 &&
          count < selected.value.length &&
          changes.value[tag.id] === undefined,
        checked: changes.value[tag.id] ?? count === selected.value.length,
      };
    }),
);
const request = computed(() => ({
  ids: selected.value,
  revision: revision.value,
  mode: mode.value,
  days: Number(days.value),
  date: target.value,
  add: Object.keys(changes.value).filter((id) => changes.value[id]),
  remove: Object.keys(changes.value).filter((id) => !changes.value[id]),
}));
const valid = computed(() =>
  mode.value === "tags"
    ? Object.keys(changes.value).length > 0
    : mode.value === "date"
      ? !!target.value
      : !!days.value && Number.isInteger(days.value),
);
let timer = 0,
  seq = 0;
function preview() {
  clearTimeout(timer);
  impact.value = undefined;
  error.value = "";
  const current = ++seq;
  if (!active.value || !valid.value) return;
  timer = window.setTimeout(async () => {
    try {
      const result = await api<Impact>("BulkEdit", request.value, false);
      if (current === seq) impact.value = result;
    } catch (e) {
      if (current === seq) error.value = String(e);
    }
  }, 100);
}
watch(request, preview, { deep: true });
onUnmounted(() => {
  seq++;
  clearTimeout(timer);
});
async function open(next: Mode, e: MouseEvent) {
  if (!s.selected.length) return;
  source.value = e.currentTarget as HTMLElement;
  selected.value = [...s.selected];
  revision.value = s.snapshot.revision;
  mode.value = next;
  days.value = 1;
  target.value = shiftDay(s.boot?.today || dayString(new Date()), 1);
  search.value = "";
  changes.value = {};
  active.value = true;
  await nextTick();
  dialog.value?.showModal();
}
function close() {
  if (busy.value) return;
  seq++;
  clearTimeout(timer);
  dialog.value?.close();
  active.value = false;
  source.value?.focus();
}
async function commit() {
  const count = impact.value?.count;
  if (busy.value || !count || impact.value?.blocked) return;
  busy.value = true;
  try {
    await api("BulkEdit", request.value, true);
    s.selected = [];
    busy.value = false;
    close();
    s.inform(
      (mode.value === "tags" ? "已更新标签 · " : "已调整日期 · ") +
        count +
        " 项",
    );
    await s.load();
  } catch (e) {
    error.value = String(e);
    busy.value = false;
  }
}
</script>
<template>
  <button
    class="icon-button"
    aria-label="批量改期"
    :disabled="!s.selected.length"
    @click="open('date', $event)"
  >
    <CalendarClock :size="15" />
  </button>
  <button
    class="icon-button"
    aria-label="批量设置标签"
    :disabled="!s.selected.length"
    @click="open('tags', $event)"
  >
    <Tags :size="15" />
  </button>
  <Teleport to="body">
    <dialog
      v-if="active"
      ref="dialog"
      v-motion
      class="task-settings-dialog bulk-edit"
      :aria-label="mode === 'tags' ? '批量设置标签' : '批量改期'"
      @cancel.prevent="close"
      @keydown.esc.stop.prevent="close"
    >
      <header class="dialog-header">
        <strong>{{ mode === "tags" ? "批量设置标签" : "批量改期" }}</strong>
        <small>已选 {{ selected.length }} 项</small>
        <button
          class="icon-button"
          aria-label="关闭批量操作"
          :disabled="busy"
          @click="close"
        >
          <X :size="16" />
        </button>
      </header>
      <div class="dialog-body">
        <template v-if="mode === 'tags'">
          <label class="search-control"
            ><Search :size="14" /><input
              v-model="search"
              aria-label="搜索批量标签"
              placeholder="搜索标签"
          /></label>
          <p class="muted small">
            横线表示部分任务已有。只更改本次勾选或取消的标签。
          </p>
          <div class="bulk-tags">
            <div v-for="t in tags" :key="t.id" class="bulk-tag">
              <label>
                <input
                  type="checkbox"
                  :aria-label="'批量标签 ' + t.name"
                  :indeterminate="t.mixed"
                  :checked="t.checked"
                  :disabled="busy"
                  @change="
                    changes[t.id] = ($event.target as HTMLInputElement).checked
                  "
                />
                <span class="tag-chip" :style="tagStyle(t)">{{ t.name }}</span>
                <small>{{ t.count }} / {{ selected.length }}</small>
              </label>
              <template v-if="changes[t.id] !== undefined">
                <small>{{ changes[t.id] ? "全部添加" : "全部移除" }}</small>
                <button
                  class="icon-button"
                  :aria-label="'撤回标签更改 ' + t.name"
                  @click="delete changes[t.id]"
                >
                  <RotateCcw :size="13" />
                </button>
              </template>
            </div>
            <p v-if="!tags.length" class="muted">没有可选标签</p>
          </div>
        </template>
        <template v-else>
          <div class="bulk-modes">
            <button
              :aria-pressed="mode === 'date'"
              :disabled="busy"
              @click="mode = 'date'"
            >
              统一移至
            </button>
            <button
              :aria-pressed="mode === 'shift'"
              :disabled="busy"
              @click="mode = 'shift'"
            >
              按天平移
            </button>
          </div>
          <input
            v-if="mode === 'date'"
            v-model="target"
            type="date"
            min="2000-01-01"
            max="2100-12-31"
            aria-label="统一目标日期"
            :disabled="busy"
          />
          <label v-else class="bulk-offset"
            ><input
              v-model.number="days"
              type="number"
              min="-3660"
              max="3660"
              step="1"
              aria-label="平移天数"
              :disabled="busy"
            />天 <small>负数提前，正数顺延</small></label
          >
          <p class="muted small">
            从起始日移动会平移整段计划及未完成子任务。进行中的计划只移动选中日，保留原有历史。
          </p>
          <article v-for="line in impact?.lines" :key="line.id">
            <strong>{{ line.title }}</strong>
            <p>
              {{ line.from || "未排期" }}<ArrowRight :size="13" />{{ line.to
              }}{{ line.end && line.end !== line.to ? " 至 " + line.end : "" }}
            </p>
            <small
              >子任务 {{ line.children }}（独立 {{ line.independent }}） · 提醒
              {{ line.reminders }} · 时段 {{ line.blocks }}</small
            >
            <p class="error" v-for="message in line.warnings" :key="message">
              {{ message }}
            </p>
          </article>
        </template>
        <p v-if="error" class="error" role="alert">{{ error }}</p>
      </div>
      <footer class="dialog-footer">
        <small role="status">{{
          impact?.blocked
            ? "请先处理冲突"
            : impact
              ? "将修改 " + impact.count + " 项"
              : valid && !error
                ? "正在预览…"
                : ""
        }}</small>
        <button class="button" :disabled="busy" @click="close">取消</button>
        <button
          class="button primary"
          :disabled="busy || !impact?.count || impact.blocked"
          @click="commit"
        >
          确认{{ mode === "tags" ? "修改标签" : "改期" }}
        </button>
      </footer>
    </dialog>
  </Teleport>
</template>
<style scoped>
.bulk-edit {
  max-width: min(420px, calc(100vw - 24px));
  font-size: 0.87rem;
}
.bulk-edit .dialog-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-height: 60vh;
  overflow: auto;
}
.bulk-edit .dialog-header small {
  flex: 1;
  margin-left: 8px;
}
.bulk-edit small {
  font-size: 0.78rem;
  color: var(--muted);
}
.bulk-edit .dialog-footer small {
  margin-right: auto;
}
.bulk-modes,
.bulk-offset,
.bulk-tag,
.bulk-tag label,
.bulk-edit article p {
  display: flex;
  align-items: center;
  gap: 6px;
}
.bulk-modes {
  padding: 3px;
  background: var(--secondary);
  border-radius: 6px;
}
.bulk-modes button {
  flex: 1;
  padding: 4px;
  border-radius: 5px;
  color: var(--muted);
}
.bulk-modes button[aria-pressed="true"] {
  color: var(--text);
  background: var(--surface);
  box-shadow: 0 1px 3px #0001;
}
.bulk-edit article {
  border-top: 1px solid var(--border-subtle);
  padding-top: 7px;
  display: grid;
  gap: 4px;
  overflow-wrap: anywhere;
}
.bulk-edit article strong {
  font-weight: 540;
}
.bulk-offset input {
  width: 88px;
}
.bulk-edit .bulk-tag {
  min-height: 34px;
}
.bulk-tag label {
  flex: 1;
  gap: 9px;
  cursor: pointer;
}
.bulk-tag .tag-chip {
  max-width: 135px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.bulk-edit .search-control {
  flex: none;
}
.bulk-edit .search-control input {
  flex: 1;
  min-width: 0;
}
.bulk-edit .error {
  overflow-wrap: anywhere;
}
</style>
