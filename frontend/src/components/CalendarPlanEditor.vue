<script setup lang="ts">
import { ref, computed, onMounted, watch } from "vue";
import { X, ArrowRight, AlertCircle } from "lucide-vue-next";
import { useTodo } from "../stores/todo";
import { api } from "../api";
import { type Task, shiftDay } from "../api/types";
import { restoreDialogFocus } from "../composables/dialogFocus";
import {
  taskSpan,
  dateOf,
  stringifySpan,
  startOf,
  endOf,
  delta,
  shiftClock,
  fitSpan,
  outsidePlan,
  type Span,
} from "../composables/calendar";
const props = defineProps<{
  task: Task;
  tree: Task[];
  target?: string;
  proposed?: Span;
  milestone?: string;
  initialMilestone?: string;
}>();
const emit = defineEmits<{ close: []; saved: [] }>();
const s = useTodo(),
  dialog = ref<HTMLDialogElement>(),
  busy = ref(false),
  error = ref("");
const root = props.tree.find((t) => t.id === props.task.rootId)!;
const isMarker = props.milestone !== undefined;
const copyEnd = ref(false),
  markDay = ref(props.milestone || "");
const original = taskSpan(props.task);
const distance = props.target && root.date ? delta(props.target, root.date) : 0;
const start = ref(
  dateOf(props.proposed?.start ?? shiftClock(original.start, distance)),
);
const end = ref(
  props.proposed
    ? props.proposed.end
      ? dateOf(props.proposed.end)
      : ""
    : original.end
      ? dateOf(shiftClock(original.end, distance))
      : "",
);
const oneDay = ref(!!props.target && !props.task.parentId);
const shorten = ref(new Set<string>());
const span = computed<Span>(() => ({
  start: start.value
    ? shiftClock(original.start, delta(start.value, dateOf(original.start)))
    : 0,
  end:
    isMarker && copyEnd.value && markDay.value
      ? endOf(markDay.value)
      : end.value
        ? original.end
          ? shiftClock(original.end, delta(end.value, dateOf(original.end)))
          : endOf(end.value)
        : null,
}));
const affected = computed(() => {
  const result: { task: Task; proposed: Span; outside: boolean }[] = [];
  const byId = new Map<string, Span>([[props.task.id, span.value]]);
  for (const child of props.tree) {
    if (!child.parentId || child.status !== "pending") continue;
    const parent = byId.get(child.parentId);
    if (!parent) continue;
    const current = taskSpan(child);
    const outside = !child.followParent && outsidePlan(current, parent);
    const proposed = child.followParent
      ? parent
      : outside
        ? fitSpan(current, parent)
        : current;
    byId.set(child.id, proposed);
    result.push({ task: child, proposed, outside });
  }
  return result;
});
const repairs = computed(() => affected.value.filter((v) => v.outside));
const blocked = computed(() =>
  repairs.value.some((v) => !shorten.value.has(v.task.id)),
);
const parent = props.tree.find((t) => t.id === props.task.parentId);
const conflict = computed(
  () =>
    oneDay.value &&
    props.target &&
    props.target >= dateOf(original.start) &&
    (!original.end || props.target <= dateOf(original.end)) &&
    props.target !== root.occurrenceDate,
);
const message = computed(() => {
  if (oneDay.value)
    return conflict.value ? "目标日期已有此任务，请另选日期或整体平移。" : "";
  if (
    !span.value.start ||
    (span.value.end !== null && span.value.end < span.value.start)
  )
    return "请检查起止日期。";
  if (parent && outsidePlan(span.value, taskSpan(parent)))
    return "请在父任务范围内排期。";
  return "";
});
watch([start, end, markDay, copyEnd], () => shorten.value.clear());
restoreDialogFocus();
onMounted(() => dialog.value?.showModal());
async function save() {
  if (busy.value || message.value) return;
  busy.value = true;
  try {
    const kind = oneDay.value
      ? "day"
      : isMarker && !copyEnd.value
        ? "milestone"
        : "range";
    await api("CalendarEdit", {
      ...s.command(props.task),
      expectedVersion: root.version,
      date: props.target && !props.task.parentId ? props.target : null,
      span: kind === "range" ? span.value : undefined,
      calendar: {
        kind,
        milestone: isMarker ? markDay.value : undefined,
        repairs:
          kind === "range"
            ? Object.fromEntries(
                repairs.value.map((x) => [x.task.id, x.proposed]),
              )
            : undefined,
      },
    });
    emit("saved");
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <Teleport to="body">
    <dialog
      ref="dialog"
      class="task-settings-dialog calendar-editor"
      aria-label="调整计划"
      @pointerdown.stop
      @cancel.prevent="!busy && emit('close')"
      @keydown.esc.prevent.stop="!busy && emit('close')"
    >
      <header class="dialog-header">
        <strong>{{
          isMarker ? "里程碑" : target ? "移动任务" : "调整计划"
        }}</strong
        ><button
          class="icon-button"
          aria-label="关闭调整计划"
          @click="emit('close')"
          :disabled="busy"
        >
          <X :size="15" />
        </button>
      </header>
      <div class="dialog-body">
        <h3>{{ task.title }}</h3>
        <p class="meta">原计划 {{ stringifySpan(original) }}</p>
        <div v-if="isMarker">
          <label class="field"
            ><span>里程碑日期</span
            ><input v-model="markDay" type="date" aria-label="里程碑日期"
          /></label>
          <label v-if="markDay && task.status === 'pending'" class="check-label"
            ><input
              type="checkbox"
              v-model="copyEnd"
            />同时调整计划截止日</label
          >
          <p class="meta">清空日期可移除里程碑。</p>
        </div>
        <template v-else>
          <div v-if="target && !task.parentId" class="scope-bar">
            <button :aria-pressed="oneDay" @click="oneDay = true">
              仅这一天</button
            ><button :aria-pressed="!oneDay" @click="oneDay = false">
              整体平移
            </button>
          </div>
          <p v-if="oneDay" class="meta">
            仅移动 {{ root.date }} 至 {{ target }}，其余日期保持不变。
          </p>
          <div v-else class="dates">
            <label class="field"
              ><span>开始日期</span
              ><input type="date" v-model="start" aria-label="计划开始日期"
            /></label>
            <label class="field"
              ><span>截止日期</span
              ><input type="date" v-model="end" aria-label="计划截止日期"
            /></label>
          </div>
          <p v-if="parent" class="meta">
            父任务 {{ stringifySpan(taskSpan(parent))
            }}{{ task.followParent ? " · 保存后独立排期" : "" }}
          </p>
          <p v-if="affected.length" class="meta">
            {{ affected.length }} 项待办子任务，{{
              affected.filter((x) => x.task.followParent).length
            }}
            项跟随，独立排期按原日期保留。
          </p>
          <p v-if="root.remindAt" class="meta">
            提醒 {{ new Date(root.remindAt).toLocaleString() }}
            <template v-if="target && !task.parentId"
              >将改为 {{ target }} 同一时刻</template
            >
          </p>
        </template>
        <div
          v-if="!oneDay && (!isMarker || copyEnd) && repairs.length"
          class="repair"
        >
          <strong><AlertCircle :size="14" />以下子任务超出新范围</strong>
          <p class="meta">逐项确认调整，或取消以保留原计划。</p>
          <label v-for="item in repairs" :key="item.task.id"
            ><input
              type="checkbox"
              v-model="shorten"
              :value="item.task.id"
            /><span
              >{{ item.task.title
              }}<small
                >{{ stringifySpan(taskSpan(item.task)) }}
                <ArrowRight :size="12" />
                {{ stringifySpan(item.proposed) }}</small
              ></span
            ></label
          >
        </div>
        <p class="error" role="alert" v-if="message || error">
          {{ message || error }}
        </p>
      </div>
      <footer class="dialog-footer">
        <button class="button" :disabled="busy" @click="emit('close')">
          取消</button
        ><button
          class="button primary"
          :disabled="
            busy || !!message || (!oneDay && (!isMarker || copyEnd) && blocked)
          "
          @click="save"
        >
          确认调整
        </button>
      </footer>
    </dialog>
  </Teleport>
</template>
<style scoped>
.calendar-editor {
  width: min(420px, calc(100vw - 24px));
  overflow: hidden;
}
.dialog-body {
  overflow-wrap: anywhere;
}
.meta {
  margin: 6px 0 12px;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.65;
}
.scope-bar,
.dates {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}
.scope-bar {
  padding: 3px;
  background: var(--secondary);
  border-radius: 7px;
  margin: 10px 0;
  font-size: 12px;
}
.scope-bar button {
  padding: 6px;
  border-radius: 5px;
}
.scope-bar button[aria-pressed="true"] {
  background: var(--surface);
  box-shadow: 0 1px 3px #0001;
}
.repair {
  padding-top: 12px;
  border-top: 1px solid var(--border);
  font-size: 12px;
}
.repair strong,
.repair label,
.repair small {
  display: flex;
  align-items: center;
  gap: 6px;
}
.repair label {
  padding: 6px 0;
}
.repair small {
  color: var(--muted);
  font-size: 10px;
  flex-wrap: wrap;
}
.dates input {
  min-width: 0;
  width: 100%;
}
</style>
