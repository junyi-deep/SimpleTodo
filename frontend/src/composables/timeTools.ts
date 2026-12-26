import { api, previewMode, confirmAction } from "../api";
import {
  type Task,
  type Countdown,
  type ReminderRule,
  dayString,
} from "../api/types";
import { useTodo } from "../stores/todo";
import { localMinute } from "./taskTime";

export interface FocusChoice {
  id: string;
  title: string;
  date: string;
  path: string;
  queued: boolean;
}
export interface TimeItem {
  kind: "countdown" | "focus";
  id: string;
}
export function formatDuration(seconds: number) {
  const h = Math.floor(seconds / 3600),
    m = Math.floor(seconds / 60) % 60,
    s = seconds % 60;
  return [
    h ? h + " 小时" : "",
    m ? m + " 分钟" : "",
    s || (!h && !m) ? s + " 秒" : "",
  ]
    .filter(Boolean)
    .join(" ");
}
export const stamp = (at: number) => localMinute(at).replace("T", " ");
export function openTimeItem(kind: TimeItem["kind"], id: string) {
  if (previewMode) {
    const url = new URL(location.href);
    url.searchParams.set("window", "focus");
    url.searchParams.set(kind, id);
    window.open(url, "_blank");
    return Promise.resolve();
  }
  return api("OpenTimeItem", kind, id);
}
export async function focusTask(task: Task) {
  const store = useTodo();
  if (task.status !== "pending") {
    store.inform("请先选择一项未完成的任务");
    return;
  }
  await store.metadata();
  if (["running", "paused"].includes(store.boot?.focus?.state || "")) {
    if (await confirmAction("已有计时，不会替换当前任务。打开专注窗口查看？"))
      await api("ShowWindow", "focus");
    return;
  }
  await openTimeItem("focus", task.id);
}
export function countdownLeft(c: Countdown, now: number) {
  if (c.allDay) {
    const date = (ms: number) =>
      Date.parse(dayString(new Date(ms)) + "T00:00:00Z");
    const days = (date(c.target) - date(now)) / 86400000;
    if (days === 0) return "今天";
    return days > 0 ? days + " 天" : "已到期";
  }
  const sec = Math.ceil((c.target - now) / 1000);
  if (sec <= 0) return "已到期";
  const days = Math.floor(sec / 86400);
  return (
    (days ? days + " 天 " : "") +
    [Math.floor(sec / 3600) % 24, Math.floor(sec / 60) % 60, sec % 60]
      .map((x) => String(x).padStart(2, "0"))
      .join(":")
  );
}
export function isOccurrence(c: Countdown, day: string) {
  const d = new Date(day + "T12:00:00"),
    anchor = new Date(c.anchorDate + "T12:00:00");
  if (day < c.anchorDate || !c.onCalendar || c.archived) return false;
  if (c.frequency === "none") return day === c.anchorDate;
  if (c.frequency === "daily") return true;
  if (c.frequency === "weekly") return d.getDay() === anchor.getDay();
  if (c.frequency === "yearly" && d.getMonth() !== anchor.getMonth())
    return false;
  const last = new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate();
  return (
    d.getDate() ===
    (c.shortMonth === "skip"
      ? anchor.getDate()
      : Math.min(anchor.getDate(), last))
  );
}
export function nextAlarm(
  kind: ReminderRule["kind"],
  task: Task,
  input: string,
  minutes: number,
  now = Date.now(),
) {
  const end = task.endAt ?? task.plannedEnd;
  if (kind === "end" && !end)
    return { error: "未设置截止时间，请先在任务详情中设置。" };
  const at =
    kind === "start"
      ? task.startAt - minutes * 60000
      : kind === "end"
        ? end! - minutes * 60000
        : new Date(input).getTime();
  if (!Number.isFinite(at) || !Number.isFinite(minutes) || minutes < 0)
    return { error: "请填写有效的提醒时间。" };
  if (at <= now) return { error: "提醒时间已过，请调整时刻或提前量。" };
  if (kind !== "daily") return { at, hint: "只提醒一次，完成或删除后停止。" };
  if (at < task.startAt)
    return { error: "首个提醒早于任务开始，请改为「开始前」或「仅一次」。" };
  if (end && dayString(new Date(end)) < input.slice(0, 10))
    return { error: "已超出任务日期范围，可改为「仅一次」。" };
  if (end) {
    const last = new Date(dayString(new Date(end)) + "T" + input.slice(11));
    if (last.getTime() > end) last.setDate(last.getDate() - 1);
    if (last.getTime() < at) return { error: "截止前没有可用的提醒时刻。" };
    return { at, hint: "最后一次 " + stamp(last.getTime()) + "，完成后停止。" };
  }
  return { at, hint: "每天同一时刻，完成或删除后停止。" };
}
