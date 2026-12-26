import { computed, ref, unref, type MaybeRef } from "vue";
import { dayString, type Task } from "../api/types";

export function localMinute(ms: number) {
  const d = new Date(ms);
  return dayString(d) + "T" + d.toTimeString().slice(0, 5);
}

// Keep seconds and milliseconds intact when a minute-precision field is untouched.
export function useTaskTime(task: MaybeRef<Task>) {
  const originalStart = computed(
    () => unref(task).startAt || unref(task).createdAt,
  );
  const originalEnd = computed(() => {
    const value = unref(task);
    return value.plannedEnd === undefined ? value.endAt : value.plannedEnd;
  });
  const start = ref(localMinute(originalStart.value));
  const end = ref(originalEnd.value ? localMinute(originalEnd.value) : "");
  const follow = ref(!!unref(task).followParent);
  const span = computed(() =>
    follow.value
      ? {
          start: originalStart.value,
          end: originalEnd.value,
          followParent: true,
        }
      : {
          start:
            start.value === localMinute(originalStart.value)
              ? originalStart.value
              : new Date(start.value).getTime(),
          end: !end.value
            ? null
            : originalEnd.value && end.value === localMinute(originalEnd.value)
              ? originalEnd.value
              : new Date(end.value).getTime(),
          followParent: false,
        },
  );
  const spanChanged = computed(
    () =>
      follow.value !== !!unref(task).followParent ||
      (!follow.value &&
        (span.value.start !== originalStart.value ||
          span.value.end !== originalEnd.value)),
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
