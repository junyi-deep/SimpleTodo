<script setup lang="ts">
import { ref, watch, onMounted, onUnmounted, computed, nextTick } from "vue";
import {
  Search,
  SlidersHorizontal,
  Inbox,
  GripVertical,
  RotateCcw,
  CalendarPlus,
  CalendarCheck2,
  X,
} from "lucide-vue-next";
import { api } from "../api";
import { useTodo } from "../stores/todo";
import { type Task, type Snapshot } from "../api/types";
import {
  type CalendarState,
  type Change,
  dateOf,
  stamp,
  delta,
  shiftClock,
  clock,
  startOf,
  endOf,
} from "../composables/calendar";
import CustomSelect from "./CustomSelect.vue";
import { startTaskDrag } from "../composables/taskDrag";
const props = defineProps<{
  state: CalendarState;
  hidden: string[];
  text: string;
  tag: string;
  results: { task: Task; day: string }[];
  day: string;
  continuous: boolean;
  changes: Change[];
  gantt: boolean;
  busy: boolean;
}>();
const emit = defineEmits<{
  "update:hidden": [string[]];
  "update:text": [string];
  "update:tag": [string];
  "update:continuous": [boolean];
  jump: [string, Task?];
  refreshed: [];
  retry: [string];
  schedule: [Task, string];
}>();
const headings: Record<string, string> = {
  search: "筛选日历",
  settings: "日历显示",
  inbox: "待整理",
  changes: "核对会议变更",
};
const s = useTodo(),
  panel = ref(""),
  host = ref<HTMLElement>(),
  inbox = ref<Task[]>([]),
  target = ref(props.day),
  filter = ref(""),
  error = ref(""),
  busy = ref(false),
  search = ref<HTMLInputElement>();
const filtered = computed(() =>
  inbox.value.filter((t) =>
    t.title.toLowerCase().includes(filter.value.trim().toLowerCase()),
  ),
);
async function readInbox() {
  try {
    inbox.value = (
      await api<Snapshot>("Query", { view: "inbox", limit: 10000 })
    ).tasks.filter((t) => !t.parentId && !t.date && t.status === "pending");
  } catch (e) {
    error.value = String(e);
  }
}
watch(
  () => s.snapshot.revision,
  () => {
    if (panel.value === "inbox") void readInbox();
  },
);
async function toggle(name: string) {
  panel.value = panel.value === name ? "" : name;
  error.value = "";
  if (panel.value === "inbox") {
    target.value = props.day;
    await readInbox();
  }
  await nextTick();
  search.value?.focus();
}
function dismiss(e: Event) {
  if (
    !(e.target instanceof Element) ||
    host.value?.contains(e.target) ||
    e.target.closest(".select-options,dialog")
  )
    return;
  panel.value = "";
}
function dropped() {
  if (panel.value === "inbox") panel.value = "";
}
function close(e: KeyboardEvent) {
  if (
    e.key === "Escape" &&
    panel.value &&
    !(e.target as HTMLElement)?.closest(".select-options")
  ) {
    e.stopPropagation();
    e.preventDefault();
    panel.value = "";
  }
}
onMounted(() => {
  document.addEventListener("pointerdown", dismiss);
  document.addEventListener("drop", dropped, true);
  document.addEventListener("keydown", close, true);
});
onUnmounted(() => {
  document.removeEventListener("pointerdown", dismiss);
  document.removeEventListener("drop", dropped, true);
  document.removeEventListener("keydown", close, true);
});
async function resolve(c: Change, move: boolean) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    const t = await api<Task>("FindTask", c.taskId);
    const n = move && c.new ? delta(dateOf(c.new), dateOf(c.old)) : 0;
    const day = n ? dateOf(shiftClock(startOf(t.date!), n)) : t.date;
    await api("CalendarEdit", {
      ...s.command(t),
      expectedVersion: t.version,
      date: day,
      calendar: {
        kind: move ? "accept" : "ignore",
        event: String(c.new),
        previous: c.old,
      },
      span: move
        ? {
            start: shiftClock(t.startAt, n),
            end: t.endAt ? shiftClock(t.endAt, n) : null,
          }
        : undefined,
    });
    emit("refreshed");
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div ref="host" class="cal-tools">
    <button
      class="icon-button"
      aria-label="搜索日历与筛选标签"
      :class="{ active: text || tag || panel === 'search' }"
      @click="toggle('search')"
    >
      <Search :size="15" />
    </button>
    <button
      v-if="!gantt"
      class="icon-button"
      aria-label="从收集箱排期"
      :class="{ active: panel === 'inbox' }"
      @click="toggle('inbox')"
    >
      <Inbox :size="15" />
    </button>
    <button
      class="icon-button"
      aria-label="日历显示与来源"
      :class="{ active: panel === 'settings', warn: state.stale }"
      @click="toggle('settings')"
    >
      <SlidersHorizontal :size="15" />
    </button>
    <button
      v-if="changes.length"
      class="icon-button warn"
      aria-label="核对会议变更"
      @click="toggle('changes')"
    >
      <CalendarCheck2 :size="15" />{{ changes.length }}
    </button>
    <section v-if="panel" v-motion:popover class="cal-pop" @pointerdown.stop>
      <header>
        <strong>{{ headings[panel] }}</strong
        ><button
          class="icon-button"
          aria-label="关闭日历工具"
          @click="panel = ''"
        >
          <X :size="13" />
        </button>
      </header>
      <template v-if="panel === 'search'">
        <label class="cal-search"
          ><Search :size="13" /><input
            :value="text"
            ref="search"
            placeholder="搜索任务标题或描述"
            aria-label="搜索日历任务"
            @input="
              emit('update:text', ($event.target as HTMLInputElement).value)
            "
        /></label>
        <CustomSelect
          :model-value="tag"
          aria-label="日历标签"
          searchable
          @update:model-value="emit('update:tag', String($event))"
          ><option value="">全部标签</option>
          <option v-for="t in s.tags" :key="t.id" :value="t.id">
            {{ t.name }}
          </option></CustomSelect
        >
        <div class="cal-meta">
          <span>{{ results.length }} 项{{ gantt ? "计划" : "当期任务" }}</span
          ><button
            @click="
              emit('update:text', '');
              emit('update:tag', '');
            "
          >
            清空筛选
          </button>
        </div>
        <div class="cal-results">
          <button
            v-for="r in results"
            :key="r.task.id"
            @click="
              emit('jump', r.day, r.task);
              panel = '';
            "
          >
            <small>{{ r.day.slice(5) }}</small
            ><span>{{ r.task.title }}</span>
          </button>
        </div>
      </template>
      <template v-if="panel === 'settings'">
        <CustomSelect
          :model-value="s.boot?.settings.weekMode || 'monday'"
          aria-label="一周显示"
          @update:model-value="s.setting('weekMode', String($event))"
        >
          <option value="monday">周一开始</option>
          <option value="sunday">周日开始</option>
          <option value="workweek">仅工作日（周一至周五）</option>
        </CustomSelect>
        <label class="check-label"
          ><input
            type="checkbox"
            :checked="continuous"
            @change="emit('update:continuous', !continuous)"
          />跨天计划连续显示</label
        >
        <template v-if="state.sources.length">
          <div class="cal-meta">
            本机日程 ·
            {{
              state.stale
                ? "缓存待更新"
                : state.events.length
                  ? state.events.length + " 项"
                  : "当前无会议"
            }}
          </div>
          <p class="muted" v-if="state.lastSync">
            上次读取 {{ stamp(state.lastSync) }}
          </p>
          <div v-for="item in state.details" :key="item.id" class="cal-source">
            <label class="check-label"
              ><input
                type="checkbox"
                :checked="!hidden.includes(item.id)"
                @change="
                  emit(
                    'update:hidden',
                    hidden.includes(item.id)
                      ? hidden.filter((id) => id !== item.id)
                      : [...hidden, item.id],
                  )
                "
              />{{ item.name || "本机日历" }} · {{ item.source }}</label
            >
            <small v-if="item.from"
              >覆盖 {{ dateOf(item.from) }} 至 {{ dateOf(item.until - 1) }} ·
              {{ stamp(item.lastSync) }}</small
            >
            <div v-if="item.error" class="error">
              {{ item.error
              }}<button
                class="icon-button"
                :disabled="props.busy"
                :aria-label="'重试 ' + item.name"
                @click="emit('retry', item.id)"
              >
                <RotateCcw :size="13" />
              </button>
            </div>
          </div>
          <small class="muted"
            >临时隐藏只影响当前窗口，不改变授权或空闲计算。</small
          >
        </template>
      </template>
      <template v-if="panel === 'inbox'">
        <p class="muted">拖入日期格，或选择日期后点击右侧排期。</p>
        <input v-model="target" type="date" aria-label="收集箱排期日期" />
        <label class="cal-search"
          ><Search :size="13" /><input
            ref="search"
            v-model="filter"
            placeholder="搜索待整理任务"
            aria-label="搜索待整理任务"
        /></label>
        <div class="cal-results">
          <div v-for="t in filtered" :key="t.id" class="inbox-entry">
            <button
              class="calendar-task"
              :aria-label="'拖动排期 ' + t.title"
              @pointerdown="startTaskDrag($event, t.id)"
              @keydown.enter.prevent="
                emit('schedule', t, target);
                panel = '';
              "
            >
              <GripVertical :size="13" />{{ t.title }}
            </button>
            <button
              class="icon-button"
              :aria-label="'排期 ' + t.title"
              :disabled="!target"
              @click="
                emit('schedule', t, target);
                panel = '';
              "
            >
              <CalendarPlus :size="15" />
            </button>
          </div>
        </div>
        <small v-if="!filtered.length" class="muted">暂无待整理任务</small>
      </template>
      <template v-if="panel === 'changes'">
        <small v-if="changes.some((c) => !c.cancelled)" class="muted"
          >按会议改期会同步调整计划日和标题中的默认会议时间。</small
        >
        <small v-if="!changes.length" class="muted">已核对全部变更。</small>
        <div class="cal-source" v-for="item in changes" :key="item.id">
          <strong>{{ item.title }}</strong>
          <small
            >{{ stamp(item.old) }} →
            {{ item.cancelled ? "会议已取消" : stamp(item.new!) }}</small
          >
          <div class="cal-meta">
            <button :disabled="busy" @click="resolve(item, false)">
              {{ item.cancelled ? "保留待办并解除关联" : "保持原计划" }}</button
            ><button
              v-if="!item.cancelled"
              :disabled="busy"
              @click="resolve(item, true)"
            >
              按会议改期
            </button>
          </div>
        </div>
      </template>
      <p class="error" v-if="error" role="alert">{{ error }}</p>
    </section>
  </div>
</template>
<style scoped>
.cal-tools {
  display: flex;
  align-items: center;
  gap: 2px;
  position: relative;
  flex-shrink: 0;
}
.cal-tools .active {
  background: var(--secondary);
  color: var(--text);
}
.warn {
  color: var(--danger);
}
.cal-pop {
  position: fixed;
  right: 16px;
  top: 98px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: min(302px, calc(100vw - 32px));
  padding: 12px;
  z-index: 24;
  max-height: calc(100vh - 112px);
  overflow: auto;
  font-size: 12px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 9px;
  box-shadow: var(--shadow-popover);
}
header,
.cal-meta,
.inbox-entry {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.cal-meta,
.cal-source small {
  color: var(--muted);
  font-size: 11px;
}
.cal-meta button {
  color: var(--calendar-blue);
}
.cal-search {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 8px;
  background: var(--inset);
  border: 1px solid var(--border);
  border-radius: 5px;
  color: var(--muted);
}
.cal-search input {
  min-width: 0;
  flex: 1;
  color: var(--text);
  background: transparent;
  font-size: 12px;
}
.cal-results {
  display: grid;
  max-height: 290px;
  overflow: auto;
  gap: 2px;
}
.cal-results > button {
  display: flex;
  align-items: center;
  padding: 6px;
  gap: 12px;
  text-align: left;
  border-radius: 4px;
  min-width: 0;
}
.cal-results > button:hover {
  background: var(--secondary);
}
.cal-results span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cal-results small {
  flex-shrink: 0;
  color: var(--muted);
}
.cal-source {
  display: grid;
  gap: 4px;
  border-top: 1px solid var(--border-subtle);
  padding-top: 10px;
  overflow-wrap: anywhere;
}
.inbox-entry {
  min-width: 0;
}
.inbox-entry .calendar-task {
  flex: 1;
  min-width: 0;
  cursor: grab;
  display: flex;
  align-items: center;
  gap: 6px;
}
.inbox-entry .calendar-task svg {
  flex-shrink: 0;
}
.cal-pop input[type="date"] {
  border: 1px solid var(--border);
  border-radius: 5px;
  padding: 7px 8px;
}
</style>
