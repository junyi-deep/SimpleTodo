import {
  ref,
  computed,
  watch,
  onMounted,
  onUnmounted,
  nextTick,
  type Ref,
} from "vue";
import { api } from "../api";
import { useTodo } from "../stores/todo";
import { type Task, shiftDay, parseDay } from "../api/types";
import {
  type CalendarState,
  type Meeting,
  type Extras,
  keyOf,
  dateOf,
  startOf,
  endOf,
  calendarDates,
  matchesCalendar,
  shiftVisible,
} from "./calendar";
import { canLeaveEditor } from "./editorGuard";
export function useCalendar(
  panel: Ref<string>,
  mode: Ref<string>,
  month: Ref<string>,
  active: Ref<string>,
  drawer: Ref<boolean>,
  editor: Ref<Task | null>,
  local: Ref<CalendarState>,
  busy: Ref<boolean>,
  reload: () => Promise<void>,
  pick: (d: string) => Promise<void>,
  read: () => Promise<void>,
) {
  const s = useTodo(),
    weekMode = computed(() => s.boot?.settings.weekMode || "monday");
  const tag = ref(""),
    text = ref(""),
    hidden = ref<string[]>([]),
    continuous = ref(false),
    extras = ref<Extras>({ blocks: [], changes: [], milestones: {} }),
    plan = ref<{ task: Task; tree: Task[]; target: string }>();
  const slotTask = ref<Task>(),
    slotMinute = ref<number>(),
    gantt = ref<Task[]>([]);
  const days = computed(() =>
    calendarDates(month.value, active.value, mode.value, weekMode.value),
  );
  const weekdays = computed(() =>
    days.value
      .slice(0, weekMode.value === "workweek" ? 5 : 7)
      .map((d) => "日一二三四五六"[parseDay(d).getDay()]),
  );
  const busyEvents = computed(() => {
    const out = new Map<string, Meeting[]>();
    if (panel.value !== "calendar") return out;
    for (const e of local.value.events) {
      const end = dateOf(e.end - 1);
      for (
        let d =
          dateOf(e.start) < days.value[0] ? days.value[0] : dateOf(e.start);
        d <= end && d <= days.value.at(-1)!;
        d = shiftDay(d, 1)
      ) {
        if (d < days.value[0]) continue;
        if (!out.has(d)) out.set(d, []);
        out.get(d)!.push(e);
      }
    }
    return out;
  });
  const events = computed(() => {
    if (!hidden.value.length) return busyEvents.value;
    return new Map(
      [...busyEvents.value].map(([day, items]) => [
        day,
        items.filter((e) => !hidden.value.includes(e.calendarId)),
      ]),
    );
  });
  const all = computed(() => {
    if (panel.value !== "calendar") return [];
    const source = mode.value === "gantt" ? gantt.value : s.snapshot.tasks;
    const roots = new Map(
      source.filter((t) => !t.parentId).map((t) => [t.id, t.date]),
    );
    return source
      .filter(
        (t) =>
          (!t.parentId || s.boot?.settings.calendarShowChildren === "true") &&
          t.status !== "skipped" &&
          (!s.hideCompleted || t.status !== "completed") &&
          matchesCalendar(t, text.value, tag.value),
      )
      .map((task) => ({
        task,
        day: task.date || roots.get(task.rootId) || "",
      }));
  });
  const tasks = computed(() => {
    const out = new Map<string, Task[]>();
    for (const { task, day } of all.value) {
      if (!out.has(day)) out.set(day, []);
      out.get(day)!.push(task);
    }
    return out;
  });
  const rootMatches = computed(() =>
    text.value || tag.value
      ? new Set(all.value.map((x) => x.task.rootId))
      : undefined,
  );
  const matching = computed(() => {
    if (!rootMatches.value) return undefined;
    const out = new Set<string>();
    for (const { task } of all.value) {
      let item: Task | undefined = task;
      while (item && !out.has(item.id)) {
        out.add(item.id);
        item = item.parentId ? s.taskMap.get(item.parentId) : undefined;
      }
    }
    return out;
  });
  const bars = computed(() => {
    const out = new Map<string, (Task | null)[]>();
    if (!continuous.value) return out;
    const size = weekdays.value.length;
    for (let n = 0; n < days.value.length; n += size) {
      const week = days.value.slice(n, n + size);
      const items = week.map((d) => tasks.value.get(d) || []);
      // Reserve tracks only across adjacent days. A later plan can reuse a
      // vacated track, and one-day items fit into any remaining gaps.
      let previous = new Map<string, number>();
      for (const [i, day] of week.entries()) {
        const slots: (Task | null)[] = [];
        const next = new Set(items[i + 1]?.map(keyOf));
        const spans: Task[] = [],
          singles: Task[] = [];
        for (const task of items[i]) {
          const index = previous.get(keyOf(task));
          if (index !== undefined) {
            while (slots.length <= index) slots.push(null);
            slots[index] = task;
          } else if (next.has(keyOf(task))) spans.push(task);
          else singles.push(task);
        }
        let free = 0;
        for (const task of [...spans, ...singles]) {
          while (slots[free]) free++;
          slots[free++] = task;
        }
        previous = new Map<string, number>();
        slots.forEach((t, index) => {
          if (t) previous.set(keyOf(t), index);
        });
        out.set(day, slots);
      }
    }
    return out;
  });
  function spanClass(t: Task, day: string) {
    if (!continuous.value) return {};
    const n = days.value.indexOf(day),
      before = n % weekdays.value.length > 0,
      after = (n + 1) % weekdays.value.length > 0;
    const joins = (offset: number) =>
      tasks.value
        .get(shiftDay(day, offset))
        ?.some((v) => keyOf(v) === keyOf(t));
    return {
      continued: before && joins(-1),
      continues: after && joins(1),
      prior: !before && dateOf(t.startAt) < day,
      next: !after && (!t.endAt || dateOf(t.endAt) > day),
    };
  }
  let generation = 0;
  async function refresh() {
    if (panel.value !== "calendar") return;
    const n = ++generation;
    try {
      const result = await api<Extras>(
        "CalendarExtras",
        days.value[0],
        days.value.at(-1),
      );
      if (n === generation) extras.value = result;
      if (mode.value === "gantt" && (text.value || tag.value)) {
        const tasks = await api<Task[]>("GanttTasks");
        if (n === generation) gantt.value = tasks;
      }
    } catch (e) {
      s.error = String(e);
    }
  }
  async function retry(id: string) {
    if (busy.value) return;
    busy.value = true;
    try {
      local.value = await api(
        "RetryCalendar",
        id,
        days.value[0],
        days.value.at(-1),
      );
      await refresh();
    } catch (e) {
      s.error = String(e);
    } finally {
      busy.value = false;
    }
  }
  async function jump(day: string, task?: Task) {
    if (!day || !(await canLeaveEditor())) return;
    if (!days.value.includes(day) || mode.value === "gantt") {
      if (mode.value === "gantt") mode.value = "month";
      active.value = day;
      month.value = day.slice(0, 7);
      await reload();
    }
    await pick(day);
    if (task) {
      s.activeTask = task.id;
      await nextTick();
      focusTask(task.id);
    }
  }
  const saved = new Map<string, { id: string; top: number }>();
  const list = () =>
    document.querySelector<HTMLElement>(".day-drawer .task-list");
  function focusTask(id: string) {
    const el = list()?.querySelector<HTMLElement>(
      '[data-node="' + CSS.escape(id) + '"]',
    );
    el?.focus({ preventScroll: true });
    el?.scrollIntoView({ block: "nearest" });
  }
  watch([editor, active], ([newEditor, day], [prev, was]) => {
    if (panel.value !== "calendar") return;
    if (list())
      saved.set(was, {
        top: list()!.scrollTop,
        id: newEditor?.id || s.activeTask || "",
      });
    if (!newEditor)
      nextTick(() => {
        const savedDay = saved.get(day);
        if (list()) list()!.scrollTop = savedDay?.top || 0;
        if (prev && was === day) {
          s.activeTask = prev.id;
          focusTask(prev.id);
        }
      });
    if (day !== was) {
      slotTask.value = undefined;
      slotMinute.value = undefined;
    }
  });
  async function arrange(day: string, t?: Task, m?: number) {
    await jump(day);
    slotTask.value = t;
    slotMinute.value = m;
  }
  async function schedule(t: Task, day: string) {
    if (!day || s.saving || !(await canLeaveEditor())) return;
    let tree: Task[];
    try {
      tree = await api<Task[]>("ReadTree", t.rootId);
    } catch (e) {
      s.error = String(e);
      return;
    }
    const root = tree[0];
    const current = tree.find((v) => v.id === t.id);
    if (!current || current.status !== "pending" || root.date === day) return;
    if (current.followParent) {
      s.inform("此步骤跟随父任务，打开详情可取消跟随");
      return;
    }
    if (!root.date) {
      const out = await s.run(() =>
        api("CalendarEdit", {
          ...s.command(root),
          expectedVersion: root.version,
          span: { start: startOf(day), end: endOf(day) },
          date: day,
          calendar: { kind: "range" },
        }),
      );
      if (out) s.inform("已排期至 " + day);
      return;
    }
    if (
      current.parentId ||
      !root.endAt ||
      dateOf(root.startAt) !== dateOf(root.endAt)
    ) {
      plan.value = { task: current, tree, target: day };
      return;
    }
    await s.move(root, day);
  }
  async function drop(event: DragEvent, day: string) {
    const id = event.dataTransfer?.getData("text/plain");
    if (!id) return;
    const task =
      s.taskMap.get(id) || (await s.run(() => api<Task>("FindTask", id)));
    if (task) await schedule(task, day);
  }
  function stepDrawer(n: number) {
    void jump(shiftVisible(active.value, n, weekMode.value));
  }
  watch(weekMode, () => {
    if (panel.value === "calendar" && s.boot) void reload();
  });
  watch(
    [
      () => s.snapshot.revision,
      () => local.value,
      () => mode.value === "gantt" && !!(text.value || tag.value),
    ],
    refresh,
  );
  let channel: BroadcastChannel | undefined;
  onMounted(() => {
    if (typeof BroadcastChannel !== "undefined") {
      channel = new BroadcastChannel("simpletodo-calendar");
      channel.onmessage = () => {
        if (panel.value === "calendar") void read();
      };
    }
  });
  onUnmounted(() => channel?.close());
  return {
    days,
    weekdays,
    tag,
    text,
    hidden,
    continuous,
    extras,
    plan,
    busyEvents,
    events,
    tasks,
    all,
    rootMatches,
    matching,
    bars,
    spanClass,
    slotTask,
    slotMinute,
    refresh,
    retry,
    jump,
    arrange,
    schedule,
    drop,
    stepDrawer,
  };
}
