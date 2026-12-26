<script setup lang="ts">
import {
  ref,
  shallowRef,
  computed,
  watch,
  onMounted,
  onUnmounted,
  nextTick,
} from "vue";
import {
  ChevronRight,
  ChevronLeft,
  ChevronDown,
  ChevronsLeft,
  ChevronsRight,
  Focus,
  Diamond,
  CalendarRange,
  LocateFixed,
  Infinity as Unlimited,
  Layers,
  Magnet,
} from "lucide-vue-next";
import { api, listen } from "../api";
import { useTodo } from "../stores/todo";
import { type Task, dayString, shiftDay } from "../api/types";
import {
  keyOf,
  dateOf,
  taskSpan,
  stringifySpan,
  delta,
  startOf,
  endOf,
  outsidePlan,
  type Span,
  type Extras,
} from "../composables/calendar";
import {
  flattenPlan,
  adjustSpan,
  nudgeDays,
  intervals,
  type Zoom,
} from "../composables/gantt";
import CalendarPlanEditor from "./CalendarPlanEditor.vue";
const props = defineProps<{
  start: string;
  showChildren: boolean;
  showCompleted: boolean;
  query?: string;
  tag?: string;
}>();
const emit = defineEmits<{ edit: [Task]; changed: [] }>();
const s = useTodo(),
  all = shallowRef<Task[]>([]),
  baselines = ref<Record<string, number>>({}),
  milestones = ref<Record<string, string>>({}),
  host = ref<HTMLElement>(),
  busy = ref(false),
  error = ref(""),
  selected = ref(""),
  width = ref(720),
  scroll = ref(0),
  height = ref(500);
const zoom = ref<Zoom>("day"),
  snap = ref(false),
  group = ref(false),
  fold = ref(new Set<string>());
const today = computed(() => s.boot?.today || dayString(new Date()));
const initial = () =>
  today.value.startsWith(props.start.slice(0, 7)) ? today.value : props.start;
const anchor = ref(initial());
const rows = computed(() =>
  flattenPlan(
    all.value,
    today.value,
    props.showChildren,
    props.showCompleted,
    fold.value,
    s.tags,
    group.value,
    props.query || "",
    props.tag || "",
  ),
);
const chosen = computed(() =>
  rows.value.find((r) => r.task.id === selected.value),
);
const windowSize = computed(() => {
  const pw = Math.max(100, width.value - labelWidth.value);
  if (zoom.value === "fit") {
    const bounded = rows.value.filter((r) => r.task.endAt);
    if (bounded.length) {
      let start = Infinity,
        end = -Infinity;
      for (const { task } of bounded) {
        start = Math.min(start, task.startAt);
        end = Math.max(end, task.endAt!);
      }
      const from = shiftDay(dateOf(start), -1),
        count = Math.max(3, delta(dateOf(end), from) + 2);
      return { count, from, px: pw / count };
    }
  }
  const count =
    zoom.value === "week"
      ? 84
      : zoom.value === "month"
        ? 365
        : Math.max(4, Math.floor(pw / 32));
  return {
    count,
    from: shiftDay(anchor.value, -Math.floor((count - 1) / 2)),
    px: pw / count,
  };
});
const labelWidth = computed(() =>
  Math.min(256, Math.max(134, Math.floor(width.value * 0.27))),
);
const first = computed(() => windowSize.value.from),
  last = computed(() => shiftDay(first.value, windowSize.value.count - 1));
const units = computed(() =>
  intervals(
    first.value,
    windowSize.value.count,
    zoom.value === "fit" && windowSize.value.count <= 35
      ? "day"
      : zoom.value === "fit" && windowSize.value.count < 100
        ? "week"
        : zoom.value,
    windowSize.value.px,
  ),
);
const xpos = (day: string) => delta(day, first.value) * windowSize.value.px;
const inView = (d: string) => d >= first.value && d <= last.value;
const pos = (d: string) => ({ left: xpos(d) + windowSize.value.px / 2 + "px" });
const rowHeight = 40;
const shown = computed(() => {
  const from = Math.max(0, Math.floor(scroll.value / rowHeight) - 6);
  const until = Math.min(
    rows.value.length,
    from + Math.ceil(height.value / rowHeight) + 14,
  );
  return { from, until, items: rows.value.slice(from, until) };
});
const gesture = shallowRef<{
  task: Task;
  mode: string;
  x: number;
  target: HTMLElement;
  id: number;
  span: Span;
  point?: string;
}>();
const ghost = ref<{
  id: string;
  span: Span;
  steps: number;
  x: number;
  y: number;
  mark?: string;
}>();
const modal = ref<{
  task: Task;
  tree: Task[];
  proposed?: Span;
  milestone?: string;
}>();
let pending = Promise.resolve(),
  unsubscribe: (() => void) | undefined,
  observer: ResizeObserver,
  revision = 0,
  hideTimer: number | undefined;
function reposition() {
  if (!host.value) return;
  width.value = host.value.clientWidth;
  height.value = host.value.clientHeight;
  scroll.value = host.value.scrollTop;
}
async function load() {
  if (busy.value) return;
  const n = ++revision;
  try {
    const [tasks, extras] = await Promise.all([
      api<Task[]>("GanttTasks"),
      api<Extras>("CalendarExtras", first.value, last.value),
    ]);
    if (n !== revision) return;
    all.value = tasks;
    milestones.value = extras.milestones;
    baselines.value = extras.baselines || {};
  } catch (e) {
    error.value = String(e);
  }
}
watch(
  () => props.start,
  () => {
    anchor.value = initial();
    if (zoom.value === "fit") zoom.value = "day";
  },
);
function step(direction: number) {
  if (zoom.value === "fit") zoom.value = "month";
  anchor.value = shiftDay(
    anchor.value,
    direction * Math.max(1, Math.floor(windowSize.value.count * 0.8)),
  );
}
function locate(d: string) {
  if (zoom.value === "fit") zoom.value = "day";
  anchor.value = d;
}
function goToday() {
  locate(today.value);
}
function cancel() {
  const g = gesture.value;
  gesture.value = undefined;
  ghost.value = undefined;
  if (g?.target.hasPointerCapture(g.id)) g.target.releasePointerCapture(g.id);
}
function esc(e: KeyboardEvent) {
  if (e.key === "Escape" && gesture.value) {
    e.preventDefault();
    e.stopImmediatePropagation();
    cancel();
  }
}
onMounted(async () => {
  try {
    fold.value = new Set(
      JSON.parse(localStorage.getItem("simpletodo:gantt:fold") || "[]"),
    );
  } catch {}
  observer = new ResizeObserver(reposition);
  if (host.value) observer.observe(host.value);
  reposition();
  window.addEventListener("keydown", esc, true);
  window.addEventListener("blur", cancel);
  document.addEventListener("todo:gantt-today", goToday);
  await load();
  unsubscribe = await listen("todo:changed", load);
});
onUnmounted(() => {
  unsubscribe?.();
  observer?.disconnect();
  cancel();
  clearTimeout(hideTimer);
  window.removeEventListener("keydown", esc, true);
  window.removeEventListener("blur", cancel);
  document.removeEventListener("todo:gantt-today", goToday);
});
function toggle(t: Task) {
  const id = keyOf(t);
  if (fold.value.has(id)) fold.value.delete(id);
  else fold.value.add(id);
  localStorage.setItem(
    "simpletodo:gantt:fold",
    JSON.stringify([...fold.value]),
  );
}
const values = (t: Task) =>
  ghost.value?.id === t.id ? ghost.value.span : taskSpan(t);
function line(v: Span) {
  const x = Math.max(0, xpos(dateOf(v.start)));
  const right = v.end
    ? Math.min(xpos(shiftDay(dateOf(v.end), 1)), xpos(shiftDay(last.value, 1)))
    : xpos(shiftDay(last.value, 1));
  return {
    left: x + "px",
    width: Math.max(5, right - x - 1) + "px",
    display: right <= x ? "none" : undefined,
  };
}
const baseline = (t: Task) => baselines.value[keyOf(t)] || t.plannedEnd || 0;
const latest = (t: Task) => t.extendedUntil || t.plannedEnd || 0;
const lag = (t: Task) =>
  baseline(t) && latest(t) && dateOf(baseline(t)) >= dateOf(t.startAt)
    ? Math.max(0, delta(dateOf(latest(t)), dateOf(baseline(t))))
    : 0;
function begin(e: PointerEvent, t: Task, mode: string) {
  if (
    e.button !== 0 ||
    busy.value ||
    gesture.value ||
    (t.status !== "pending" && mode !== "marker")
  )
    return;
  clearTimeout(hideTimer);
  ghost.value = undefined;
  e.preventDefault();
  const target = e.currentTarget as HTMLElement;
  target.setPointerCapture(e.pointerId);
  target.focus({ preventScroll: true });
  selected.value = t.id;
  gesture.value = {
    task: t,
    x: e.clientX,
    mode,
    target,
    id: e.pointerId,
    span: taskSpan(t),
    point: milestones.value[keyOf(t)],
  };
}
function move(e: PointerEvent) {
  const g = gesture.value;
  if (!g || g.id !== e.pointerId) return;
  const n = Math.round((e.clientX - g.x) / windowSize.value.px);
  const v = adjustSpan(g.span, g.mode, n, snap.value, endOf(last.value));
  const mark =
    g.mode === "marker" && g.point ? shiftDay(g.point, n) : undefined;
  ghost.value = {
    id: g.task.id,
    span: mark ? g.span : v,
    steps: mark
      ? n
      : g.mode === "end"
        ? delta(dateOf(v.end!), dateOf(g.span.end ?? endOf(last.value)))
        : delta(dateOf(v.start), dateOf(g.span.start)),
    x: e.clientX,
    y: e.clientY,
    mark,
  };
}
async function finish(e: PointerEvent) {
  const g = gesture.value,
    v = ghost.value;
  if (!g || g.id !== e.pointerId) return;
  cancel();
  if (!v?.steps) {
    if (g.mode === "marker") editor(g.task, undefined, g.point);
    return;
  }
  if (v.mark) {
    editor(g.task, undefined, v.mark);
    return;
  }
  ghost.value = v;
  pending = pending.then(async () => {
    await save(g.task, v.span);
    if (ghost.value === v) ghost.value = undefined;
  });
}
function treeFor(t: Task) {
  return all.value.filter((n) => n.rootId === t.rootId);
}
function editor(t: Task, proposed?: Span, milestone?: string) {
  selected.value = t.id;
  if (t.status !== "pending" && milestone === undefined) return emit("edit", t);
  modal.value = { task: t, tree: treeFor(t), proposed, milestone };
}
async function saved() {
  modal.value = undefined;
  emit("changed");
  await load();
}
async function save(t: Task, span: Span) {
  const tree = treeFor(t),
    root = tree.find((n) => n.id === t.rootId);
  if (!root) return;
  const touched = new Set([t.id]);
  let needsRepair = false;
  for (const n of tree) {
    if (!n.parentId || !touched.has(n.parentId) || n.status !== "pending")
      continue;
    if (n.followParent) touched.add(n.id);
    else if (outsidePlan(taskSpan(n), span)) needsRepair = true;
  }
  const parent = t.parentId && tree.find((n) => n.id === t.parentId);
  if (
    needsRepair ||
    t.followParent ||
    (parent && outsidePlan(span, taskSpan(parent)))
  ) {
    ghost.value = undefined;
    editor(t, span);
    return;
  }
  busy.value = true;
  revision++;
  error.value = "";
  try {
    await api("CalendarEdit", {
      ...s.command(t),
      expectedVersion: root.version,
      span,
      calendar: { kind: "range" },
    });
    emit("changed");
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
    await load();
  }
}
function keyboard(e: KeyboardEvent, t: Task, mode: string) {
  if (
    gesture.value ||
    t.status !== "pending" ||
    !["ArrowLeft", "ArrowRight"].includes(e.key)
  )
    return;
  e.preventDefault();
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
  pending = pending.then(async () => {
    const task = all.value.find((n) => n.id === t.id);
    if (!task) return;
    const at = mode === "end" && task.endAt ? task.endAt : task.startAt;
    const offset = nudgeDays(
      at,
      e.key === "ArrowLeft" ? -1 : 1,
      snap.value,
      e.shiftKey,
    );
    const span = adjustSpan(
      taskSpan(task),
      mode,
      offset,
      false,
      endOf(last.value),
    );
    if (span.start === task.startAt && span.end === task.endAt) return;
    const steps = delta(
      dateOf(mode === "end" ? span.end! : span.start),
      dateOf(at),
    );
    clearTimeout(hideTimer);
    ghost.value = { id: t.id, span, steps, x: rect.x, y: rect.y };
    await save(task, span);
    if (error.value) ghost.value = undefined;
    else hideTimer = window.setTimeout(() => (ghost.value = undefined), 900);
  });
}
const mark = (t: Task) =>
  (ghost.value?.id === t.id && ghost.value.mark) || milestones.value[keyOf(t)];
const titleFor = (t: Task) =>
  t.title +
  " · " +
  stringifySpan(values(t)) +
  (lag(t)
    ? " · 原截止 " + dateOf(baseline(t)) + " · 延期 " + lag(t) + " 天"
    : "");
const dragHint = (t: Task) =>
  titleFor(t) +
  (t.status === "pending"
    ? snap.value
      ? " · ← → 对齐周一"
      : " · ← → 按天，Shift + ← → 按周"
    : " · 双击查看");
function delayed(t: Task) {
  return lag(t) > 0 && gesture.value?.task.id !== t.id;
}
function planSpace(t: Task) {
  if (!delayed(t)) return;
  const x = Math.max(0, xpos(dateOf(t.startAt)));
  const end = Math.min(
    xpos(shiftDay(dateOf(latest(t)), 1)),
    xpos(shiftDay(last.value, 1)),
  );
  const split = xpos(shiftDay(dateOf(baseline(t)), 1));
  if (split < end)
    return split - x < 70
      ? { display: "none" }
      : { marginRight: end - split + 10 + "px" };
}
const shiftHint = computed(() => {
  const g = ghost.value;
  if (!g) return "";
  return (
    (g.mark || stringifySpan(g.span)) +
    " · " +
    (g.steps > 0 ? "+" : "") +
    g.steps +
    " 天"
  );
});
</script>
<template>
  <section class="gantt-view gantt" aria-label="甘特图">
    <header class="gantt-toolbar">
      <div class="g-segment" role="group" aria-label="甘特图缩放">
        <button
          v-for="z in ['day', 'week', 'month'] as const"
          :key="z"
          :aria-pressed="zoom === z"
          @click="zoom = z"
        >
          {{ { day: "日", week: "周", month: "月" }[z] }}
        </button>
      </div>
      <button
        class="icon-button"
        aria-label="适配全部有截止日的任务"
        :aria-pressed="zoom === 'fit'"
        @click="zoom = 'fit'"
      >
        <Focus :size="15" />
      </button>
      <button
        class="icon-button"
        aria-label="定位选中任务"
        :disabled="!chosen"
        @click="chosen && locate(dateOf(chosen.task.startAt))"
      >
        <LocateFixed :size="15" />
      </button>
      <span class="separator" />
      <button class="icon-button" aria-label="甘特图上个时段" @click="step(-1)">
        <ChevronLeft :size="14" />
      </button>
      <button
        class="g-period"
        aria-label="甘特图回到今天"
        @click="locate(today)"
      >
        {{ first.replaceAll("-", "/") }} – {{ last.replaceAll("-", "/") }}
      </button>
      <button class="icon-button" aria-label="甘特图下个时段" @click="step(1)">
        <ChevronRight :size="14" />
      </button>
      <span class="grow" />
      <button
        class="g-toggle"
        aria-label="按周一吸附"
        :aria-pressed="snap"
        @click="snap = !snap"
      >
        <Magnet :size="13" />周吸附
      </button>
      <button
        class="g-toggle"
        aria-label="按主标签分组"
        :aria-pressed="group"
        @click="group = !group"
      >
        <Layers :size="13" />按标签
      </button>
    </header>
    <div v-if="error" class="g-error" role="alert">
      {{ error }}<button @click="error = ''">知道了</button>
    </div>
    <div
      ref="host"
      class="gantt-scroll"
      :style="{ '--g-label': labelWidth + 'px' }"
      @scroll.passive="reposition"
      @pointermove="move"
      @pointerup="finish"
      @pointercancel="cancel"
    >
      <div class="gantt-head">
        <div class="gantt-label">
          <strong>计划</strong><span>{{ rows.length }} 项</span>
        </div>
        <div class="gantt-track">
          <div
            v-for="unit in units"
            :key="unit.day"
            class="gantt-day"
            :class="{ today: unit.day === today }"
            :style="{ width: unit.width + 'px' }"
            :title="unit.day"
          >
            <template v-if="unit.width >= 19"
              >{{ unit.label
              }}<small v-if="unit.width > 27">{{ unit.sub }}</small></template
            >
          </div>
        </div>
      </div>
      <div v-if="!rows.length" class="empty-plans">当前没有可显示的计划</div>
      <div class="g-body" :style="{ height: rows.length * rowHeight + 'px' }">
        <div class="g-grid">
          <i
            v-for="u in units"
            :key="u.day"
            :class="{ weekend: ['六', '日'].includes(u.sub) }"
            :style="{ width: u.width + 'px' }"
          />
          <span v-if="inView(today)" class="today-line" :style="pos(today)" />
        </div>
        <div
          :style="{ transform: 'translateY(' + shown.from * rowHeight + 'px)' }"
        >
          <div
            v-for="(row, i) in shown.items"
            :key="row.task.id"
            class="gantt-row"
            :class="{ chosen: row.task.id === selected }"
            @click="selected = row.task.id"
            @focusin="selected = row.task.id"
          >
            <div
              class="gantt-label"
              :style="{ paddingLeft: (group ? 7 : 6 + row.depth * 12) + 'px' }"
            >
              <button
                v-if="row.children && showChildren && !group"
                class="fold"
                :aria-expanded="!fold.has(keyOf(row.task))"
                :aria-label="
                  (fold.has(keyOf(row.task)) ? '展开 ' : '折叠 ') +
                  row.task.title
                "
                @click="toggle(row.task)"
              >
                <ChevronRight
                  v-if="fold.has(keyOf(row.task))"
                  :size="13"
                /><ChevronDown v-else :size="13" />
              </button>
              <span
                v-else-if="!group"
                class="dot"
                :class="{ done: row.task.status === 'completed' }"
              />
              <button
                class="g-name"
                :title="'编辑 ' + titleFor(row.task)"
                @click="emit('edit', row.task)"
              >
                <small
                  v-if="group && (!i || shown.items[i - 1].group !== row.group)"
                  >{{ row.group }}</small
                >
                <span>{{ row.task.title }}</span>
                <small
                  v-if="
                    row.children &&
                    !group &&
                    (!showChildren || fold.has(keyOf(row.task)))
                  "
                  >{{ row.children }} 子项 ·
                  {{
                    stringifySpan(row.range).replaceAll(/\d{4}-/g, "")
                  }}</small
                >
              </button>
              <div class="g-actions">
                <button
                  :aria-label="'修改里程碑 ' + row.task.title"
                  @click="
                    editor(
                      row.task,
                      undefined,
                      mark(row.task) ||
                        dateOf(row.task.endAt || row.task.startAt),
                    )
                  "
                >
                  <Diamond :size="13" />
                </button>
                <button
                  v-if="row.task.status === 'pending'"
                  :aria-label="'精确调整日期 ' + row.task.title"
                  @click="editor(row.task)"
                >
                  <CalendarRange :size="13" />
                </button>
              </div>
            </div>
            <div class="gantt-track">
              <button
                v-if="dateOf(values(row.task).start) < first"
                class="edge left"
                :aria-label="'开始日期在左侧 ' + row.task.title"
                @click="locate(dateOf(row.task.startAt))"
              >
                <ChevronsLeft :size="13" />
              </button>
              <button
                v-if="
                  !values(row.task).end || dateOf(values(row.task).end!) > last
                "
                class="edge right"
                :aria-label="
                  (row.task.endAt ? '截止日期在右侧 ' : '无截止日期 ') +
                  row.task.title
                "
                @click="
                  row.task.endAt
                    ? locate(dateOf(row.task.endAt))
                    : editor(row.task)
                "
              >
                <ChevronsRight v-if="row.task.endAt" :size="13" /><Unlimited
                  v-else
                  :size="13"
                />
              </button>
              <div
                class="gantt-bar"
                role="button"
                tabindex="0"
                :aria-label="titleFor(row.task)"
                :class="{
                  done: row.task.status === 'completed',
                  dragging: gesture?.task.id === row.task.id,
                  follows: row.task.followParent,
                }"
                :style="line(values(row.task))"
                :data-tip="dragHint(row.task)"
                @pointerdown="begin($event, row.task, 'move')"
                @keydown.self="keyboard($event, row.task, 'move')"
                @keydown.enter.self.stop.prevent="editor(row.task)"
                @keydown.space.self.stop.prevent="editor(row.task)"
                @dblclick="editor(row.task)"
              >
                <button
                  v-if="
                    row.task.status === 'pending' &&
                    inView(dateOf(row.task.startAt))
                  "
                  class="gantt-handle start"
                  :aria-label="'调整开始时间 ' + row.task.title"
                  :data-tip="'调整开始时间 · ' + dragHint(row.task)"
                  @click.stop="$event.detail === 0 && editor(row.task)"
                  @pointerdown.stop="begin($event, row.task, 'start')"
                  @keydown.stop="keyboard($event, row.task, 'start')"
                />
                <span :style="planSpace(row.task)">{{ row.task.title }}</span>
                <button
                  v-if="
                    row.task.status === 'pending' &&
                    row.task.endAt &&
                    inView(dateOf(row.task.endAt))
                  "
                  class="gantt-handle end"
                  :aria-label="'调整结束时间 ' + row.task.title"
                  :data-tip="'调整结束时间 · ' + dragHint(row.task)"
                  @click.stop="$event.detail === 0 && editor(row.task)"
                  @pointerdown.stop="begin($event, row.task, 'end')"
                  @keydown.stop="keyboard($event, row.task, 'end')"
                />
              </div>
              <div
                v-if="delayed(row.task)"
                class="late"
                :title="
                  '原截止 ' +
                  dateOf(baseline(row.task)) +
                  ' · 延期 ' +
                  lag(row.task) +
                  ' 天'
                "
                :style="
                  line({
                    start: startOf(shiftDay(dateOf(baseline(row.task)), 1)),
                    end: latest(row.task),
                  })
                "
              >
                <span>+{{ lag(row.task) }} 天</span>
              </div>
              <button
                v-if="
                  mark(row.task) &&
                  (inView(mark(row.task)) ||
                    (gesture?.mode === 'marker' &&
                      gesture.task.id === row.task.id))
                "
                class="marker"
                :aria-label="
                  '移动里程碑 ' + mark(row.task) + ' ' + row.task.title
                "
                :style="pos(mark(row.task))"
                @pointerdown.stop="begin($event, row.task, 'marker')"
                @click="
                  $event.detail === 0 &&
                  editor(row.task, undefined, mark(row.task))
                "
              >
                <Diamond :size="14" fill="currentColor" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
    <footer class="g-legend">
      <span><i />计划范围</span><span><i class="delayed" />延期</span
      ><span><Diamond :size="11" />里程碑</span><span class="grow" /><span
        >双击色条精调日期 · 方向键微调 · Esc 取消拖动</span
      >
    </footer>
    <Teleport to="body"
      ><div
        v-if="ghost"
        role="status"
        class="g-preview"
        :style="{
          left: Math.max(8, Math.min(ghost.x - 80, width - 230)) + 'px',
          top: Math.max(6, ghost.y - 42) + 'px',
        }"
      >
        {{ shiftHint }}
      </div></Teleport
    >
    <CalendarPlanEditor
      v-if="modal"
      v-bind="modal"
      @close="modal = undefined"
      @saved="saved"
    />
  </section>
</template>
<style scoped src="../styles/gantt.css"></style>
