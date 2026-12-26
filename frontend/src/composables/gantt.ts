import { type Task, type Tag, shiftDay, parseDay } from "../api/types";
import {
  keyOf,
  dateOf,
  delta,
  taskSpan,
  shiftClock,
  type Span,
  matchesCalendar,
} from "./calendar";
export interface GanttRow {
  task: Task;
  depth: number;
  children: number;
  range: Span;
  group: string;
}
export function flattenPlan(
  tasks: Task[],
  today: string,
  showChildren: boolean,
  showCompleted: boolean,
  fold: Set<string>,
  tags: Tag[],
  grouped: boolean,
  query: string,
  tag: string,
) {
  const roots = new Map<string, Task>(),
    children = new Map<string, Task[]>();
  const score = (task: Task) =>
    Math.abs(delta(task.date || today, today)) +
    (task.status === "completed" ? 100000 : 0);
  for (const task of tasks) {
    if (
      task.status === "skipped" ||
      (!showCompleted && task.status === "completed")
    )
      continue;
    if (task.parentId) {
      const items = children.get(task.parentId) || [];
      items.push(task);
      children.set(task.parentId, items);
      continue;
    }
    if (!task.date) continue;
    const key = keyOf(task),
      prev = roots.get(key);
    if (!prev || score(task) < score(prev)) roots.set(key, task);
  }
  const byOrder = (a: Task, b: Task) =>
    a.order - b.order || a.id.localeCompare(b.id);
  const rows: GanttRow[] = [];
  function add(task: Task, depth: number) {
    const items = (children.get(task.id) || []).sort(byOrder);
    const visible = grouped || !fold.has(keyOf(task));
    const start = rows.length;
    const range = taskSpan(task);
    const childRange = { start: Infinity, end: 0 } as Span;
    const row: GanttRow = {
      task,
      depth,
      children: items.length,
      range,
      group: grouped
        ? tags.find((t) => task.tagIds?.includes(t.id))?.name || "未分类"
        : "",
    };
    rows.push(row);
    let hit = matchesCalendar(task, query, tag);
    for (const child of items) {
      const sub = add(child, depth + 1);
      childRange.start = Math.min(childRange.start, sub.range.start);
      childRange.end =
        childRange.end !== null && sub.range.end
          ? Math.max(childRange.end, sub.range.end)
          : null;
      range.start = Math.min(range.start, sub.range.start);
      range.end =
        range.end && sub.range.end ? Math.max(range.end, sub.range.end) : null;
      if (!grouped && showChildren && sub.hit) hit = true;
    }
    if (items.length) row.range = childRange;
    if (!visible || !showChildren) rows.splice(start + 1);
    if (!hit) rows.splice(start, 1);
    return { range, hit };
  }
  for (const t of [...roots.values()].sort(byOrder)) add(t, 0);
  if (grouped) {
    const order = new Map(tags.map((t, i) => [t.name, i]));
    rows.sort(
      (a, b) =>
        (order.get(a.group) ?? Infinity) - (order.get(b.group) ?? Infinity),
    );
  }
  return rows;
}
export type Zoom = "day" | "week" | "month" | "fit";
export function intervals(from: string, count: number, zoom: Zoom, px: number) {
  const units: {
    day: string;
    label: string;
    sub: string;
    x: number;
    width: number;
  }[] = [];
  const stop = shiftDay(from, count);
  let d = from;
  while (d < stop) {
    const day = parseDay(d),
      mon = day.getMonth() + 1,
      n = day.getDate();
    let next = shiftDay(d, 1);
    let label = String(n),
      sub = "日一二三四五六"[day.getDay()];
    if (zoom === "week") {
      next = shiftDay(d, 7 - ((day.getDay() + 6) % 7));
      label = mon + "/" + n;
      sub = "周";
    } else if (zoom === "month" || zoom === "fit") {
      const step = zoom === "fit" && px < 0.3 ? 12 : 1;
      const date = new Date(day.getFullYear(), day.getMonth() + step, 1);
      next = dateOf(date.getTime());
      label = step === 1 ? mon + "月" : String(day.getFullYear());
      sub = step === 1 ? String(day.getFullYear()) : "年";
    } else if (n === 1 || d === from) label = mon + "/" + n;
    if (next > stop) next = stop;
    const width = delta(next, d) * px;
    units.push({ day: d, label, sub, x: delta(d, from) * px, width });
    d = next;
  }
  return units;
}
export function adjustSpan(
  span: Span,
  mode: string,
  steps: number,
  snap: boolean,
  fallback: number,
): Span {
  const original = mode === "end" ? (span.end ?? fallback) : span.start;
  if (snap && steps) {
    const d = new Date(shiftClock(original, steps)).getDay();
    steps -= ((d + 2) % 7) - 3;
  }
  const moved = shiftClock(original, steps);
  if (mode === "start")
    return { start: Math.min(moved, span.end ?? Infinity), end: span.end };
  if (mode === "end")
    return { start: span.start, end: Math.max(span.start, moved) };
  return { start: moved, end: span.end ? shiftClock(span.end, steps) : null };
}

// An arrow must always travel in its requested direction. Rounding a one-day
// nudge to the nearest Monday could leave it stationary or even move it back.
export function nudgeDays(
  at: number,
  direction: -1 | 1,
  snap: boolean,
  byWeek: boolean,
) {
  if (!snap) return direction * (byWeek ? 7 : 1);
  const sinceMonday = (new Date(at).getDay() + 6) % 7;
  return direction === 1 ? 7 - sinceMonday : -(sinceMonday || 7);
}
