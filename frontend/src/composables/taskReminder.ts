import { computed, ref, type Ref } from "vue";
import type { ReminderRule, Task } from "../api/types";
import { localMinute } from "./taskTime";
import { nextAlarm } from "./timeTools";

export interface ReminderDraft {
  kind: ReminderRule["kind"] | "";
  value: string;
  minutes: number;
  allowQuiet: boolean;
}
export function reminderDraft(t: Task): ReminderDraft {
  const a = t.alarm;
  const at = a?.fireAt || t.remindAt;
  return {
    kind: a?.kind || (at ? "daily" : ""),
    value: at ? localMinute(at) : "",
    minutes: a?.minutes ?? 15,
    allowQuiet: a?.allowQuiet ?? false,
  };
}
export function reminderText(draft: ReminderDraft) {
  const { kind, value, minutes, allowQuiet } = draft;
  if (!kind) return "";
  return (
    {
      start: "开始前 " + minutes + " 分钟",
      end: "截止前 " + minutes + " 分钟",
      daily: "每日 " + value.replace("T", " ") + " 起",
      once: "仅一次 " + value.replace("T", " "),
    }[kind] + (allowQuiet ? " · 安静时段也提醒" : "")
  );
}

type Span = { start: number; end?: number | null; followParent: boolean };
export function useTaskReminder(
  base: Ref<Task>,
  span: Ref<Span>,
  spanChanged: Ref<boolean>,
) {
  const reminder = ref(reminderDraft(base.value));
  const alarmChanged = computed(() => {
    const current = span.value.followParent ? "" : reminderText(reminder.value);
    return current !== reminderText(reminderDraft(base.value));
  });
  const alarmPreview = computed(() => {
    const d = reminder.value;
    if (!d.kind || span.value.followParent)
      return { at: undefined, hint: "", error: "" };
    const t = base.value;
    const effective = spanChanged.value
      ? {
          ...t,
          startAt: span.value.start,
          endAt: span.value.end ?? null,
          plannedEnd: span.value.end ?? null,
        }
      : t;
    return nextAlarm(d.kind, effective, d.value, d.minutes);
  });
  const alarmCommand = computed(() => {
    const t = base.value;
    if (!alarmChanged.value)
      return { remindAt: t.remindAt, reminderTime: t.reminderTime };
    const d = reminder.value;
    if (!d.kind || span.value.followParent)
      return { remindAt: null, reminderTime: null, alarm: { kind: "clear" } };
    const daily = d.kind === "daily" && !t.parentId;
    const clock = d.value.slice(11, 16);
    const fireAt = alarmPreview.value.at;
    return {
      remindAt: daily ? fireAt : null,
      reminderTime: daily ? clock : null,
      alarm: {
        kind: d.kind,
        fireAt,
        minutes: d.kind === "start" || d.kind === "end" ? d.minutes : 0,
        clock,
        allowQuiet: d.allowQuiet,
      },
    };
  });
  return { reminder, alarmChanged, alarmPreview, alarmCommand };
}
