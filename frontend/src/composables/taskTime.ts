import { computed, ref } from "vue";
import { dayString, type Task } from "../api/types";

export function localMinute(ms: number) {
  const d = new Date(ms);
  return dayString(d) + "T" + d.toTimeString().slice(0, 5);
}

// Keep seconds and milliseconds intact when a minute-precision field is untouched.
export function useTaskTime(task: Task) {
  const originalStart = task.startAt || task.createdAt;
  const originalEnd =
    task.plannedEnd === undefined ? task.endAt : task.plannedEnd;
  const start = ref(localMinute(originalStart));
  const end = ref(originalEnd ? localMinute(originalEnd) : "");
  const follow = ref(!!task.followParent);
  const span = computed(() =>
    follow.value
      ? { start: originalStart, end: originalEnd, followParent: true }
      : {
          start:
            start.value === localMinute(originalStart)
              ? originalStart
              : new Date(start.value).getTime(),
          end: !end.value
            ? null
            : originalEnd && end.value === localMinute(originalEnd)
              ? originalEnd
              : new Date(end.value).getTime(),
          followParent: false,
        },
  );
  const spanChanged = computed(
    () =>
      follow.value !== !!task.followParent ||
      (!follow.value &&
        (span.value.start !== originalStart || span.value.end !== originalEnd)),
  );
  const valid = computed(
    () =>
      follow.value ||
      (Number.isFinite(span.value.start) &&
        (span.value.end === null ||
          (Number.isFinite(span.value.end) &&
            span.value.end >= span.value.start))),
  );
  return { start, end, follow, span, spanChanged, valid };
}

export function completedRange(task: Task) {
  const a = localMinute(task.createdAt),
    b = localMinute(task.completedAt!);
  const offset =
    a.slice(0, 4) === b.slice(0, 4) &&
    a.slice(0, 4) === String(new Date().getFullYear())
      ? 5
      : 0;
  return (
    a.slice(offset).replace("T", " ") +
    " ~ " +
    (a.slice(0, 10) === b.slice(0, 10)
      ? b.slice(11)
      : b.slice(offset).replace("T", " "))
  );
}
