import {
  dayString,
  parseDay,
  shiftDay,
  type Task,
  type LocalCalendarEvent,
  type LocalCalendarState,
  type LocalCalendarSource,
} from "../api/types";

export interface ClockSlot {
  start: number;
  end: number;
}
export interface CalendarBlock extends ClockSlot {
  id: string;
  day: string;
}
export interface Availability {
  date: string;
  slots: ClockSlot[];
  minutes: number;
  stale: boolean;
}
export interface Change {
  id: string;
  taskId: string;
  title: string;
  old: number;
  new: number | null;
  cancelled: boolean;
}
export interface Extras {
  blocks: CalendarBlock[];
  milestones: Record<string, string>;
  baselines?: Record<string, number>;
  changes: Change[];
}
export interface SourceDetail extends LocalCalendarSource {
  lastSync: number;
  busyOnly: boolean;
  from: number;
  until: number;
  error: string;
}
export interface CalendarState extends LocalCalendarState {
  stale?: boolean;
  details?: SourceDetail[];
}
export interface Meeting extends LocalCalendarEvent {
  zone?: string;
  originStart?: string;
  originEnd?: string;
  day?: string;
  until?: string;
  free?: boolean;
}
export interface Hours {
  start: number;
  end: number;
  lunchStart: number;
  lunchEnd: number;
  before: number;
  after: number;
}
export const keyOf = (t: Task) => t.logicalId || t.seriesId || t.id;
export const dateOf = (value: number) => dayString(new Date(value));
export const delta = (a: string, b: string) =>
  Math.round((Date.parse(a) - Date.parse(b)) / 86400000);
export const startOf = (day: string) => new Date(day + "T00:00:00").getTime();
export const endOf = (day: string) => startOf(shiftDay(day, 1)) - 1;
export function shiftClock(value: number, days: number) {
  const d = new Date(value);
  d.setDate(d.getDate() + days);
  return d.getTime();
}
export function shiftVisible(day: string, offset: number, mode?: string) {
  if (mode !== "workweek" || !offset) return shiftDay(day, offset);
  const direction = Math.sign(offset);
  let d = day;
  for (let n = 0; n < Math.abs(offset); n++) {
    do {
      d = shiftDay(d, direction);
    } while ([0, 6].includes(parseDay(d).getDay()));
  }
  return d;
}
export function week(day: string, mode?: string) {
  const offset = (parseDay(day).getDay() + (mode === "sunday" ? 0 : 6)) % 7;
  return Array.from({ length: mode === "workweek" ? 5 : 7 }, (_, i) =>
    shiftDay(day, i - offset),
  );
}
export function calendarDates(
  month: string,
  day: string,
  view: string,
  mode?: string,
) {
  if (view !== "month") return week(day, mode);
  const first = month + "-01";
  return Array.from({ length: 6 }, (_, i) =>
    week(shiftDay(first, 7 * i), mode),
  ).flat();
}
export function matchesCalendar(task: Task, text: string, tag: string) {
  const normalized = (s: string) =>
    s.normalize("NFKC").toLocaleLowerCase().trim();
  return (
    (!tag || task.tagIds?.includes(tag)) &&
    (!text ||
      normalized([task.title, task.description].join(" ")).includes(
        normalized(text),
      ))
  );
}
export const clock = (n: number) =>
  String(Math.floor(n / 60)).padStart(2, "0") +
  ":" +
  String(n % 60).padStart(2, "0");
export const minute = (s: string) => {
  const [a, b] = s.split(":").map(Number);
  return a * 60 + b;
};
export const stamp = (ms: number) =>
  dateOf(ms) + " " + new Date(ms).toTimeString().slice(0, 5);
export function eventClock(e: Meeting, day: string) {
  if (e.allDay) return "全天";
  const a = e.start < startOf(day) ? "00:00" : stamp(e.start).slice(11),
    b = e.end > endOf(day) ? "24:00" : stamp(e.end).slice(11);
  return a + "–" + b;
}
export function meetingSlot(e: Meeting, day: string): ClockSlot {
  const [a, b] = eventClock(e, day).split("–");
  return { start: minute(a), end: Math.max(minute(a) + 1, minute(b)) };
}
export function overlap(a: ClockSlot, b: ClockSlot) {
  return a.start < b.end && a.end > b.start;
}
export type Span = { start: number; end: number | null };
export function taskSpan(t: Task): Span {
  return { start: t.startAt || t.createdAt, end: t.endAt };
}
export function stringifySpan(span: Span) {
  return dateOf(span.start) + " – " + (span.end ? dateOf(span.end) : "持续");
}
export function outsidePlan(child: Span, parent: Span) {
  return (
    dateOf(child.start) < dateOf(parent.start) ||
    !!(parent.end && (!child.end || dateOf(child.end) > dateOf(parent.end)))
  );
}
export function fitSpan(span: Span, bounds: Span): Span {
  const left = startOf(dateOf(bounds.start)),
    right = bounds.end ? endOf(dateOf(bounds.end)) : null;
  const start = Math.max(left, Math.min(span.start, right ?? Infinity));
  const end = right === null ? span.end : Math.min(right, span.end ?? right);
  return { start, end: end === null ? null : Math.max(start, end) };
}
export function overlapLanes<T extends ClockSlot>(slots: T[]) {
  // Dedicated lanes are released as soon as an earlier slot ends.
  const sorted = slots
    .slice()
    .sort((a, b) => a.start - b.start || b.end - a.end);
  const result: { slot: T; lane: number; group: { width: number } }[] = [];
  let group = { width: 0 },
    lanes: number[] = [];
  for (const slot of sorted) {
    if (lanes.every((end) => end <= slot.start)) {
      group = { width: 0 };
      lanes = [];
    }
    let lane = lanes.findIndex((end) => end <= slot.start);
    if (lane < 0) lane = lanes.length;
    lanes[lane] = slot.end;
    group.width = lanes.length;
    result.push({ slot, lane, group });
  }
  return result;
}
