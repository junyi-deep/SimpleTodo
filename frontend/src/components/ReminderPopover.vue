<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, nextTick, watch } from "vue";
import { Bell, X } from "lucide-vue-next";
import { api } from "../api";
import { useTodo } from "../stores/todo";
import type { Task, ReminderRule } from "../api/types";
import { localMinute } from "../composables/taskTime";
import { nextAlarm, stamp } from "../composables/timeTools";
const props = defineProps<{ task: Task }>(),
  emit = defineEmits<{ close: [] }>(),
  s = useTodo(),
  panel = ref<HTMLElement>(),
  error = ref(""),
  busy = ref(false);
const modes = [
  ["daily", "每日"],
  ["once", "仅一次"],
  ["start", "开始前"],
  ["end", "截止前"],
] as const;
const alarm = props.task.alarm;
const now = Date.now();
const latest =
  props.task.endAt && props.task.endAt > now + 60000
    ? props.task.endAt
    : now + 3600000;
const defaultAt = Math.max(
  Math.min(now + 3600000, latest),
  Math.ceil(props.task.startAt / 60000) * 60000,
);
const defaultKind =
  props.task.endAt && props.task.endAt < defaultAt ? "once" : "daily";
const kind = ref<ReminderRule["kind"]>(alarm?.kind || defaultKind);
let explicitKind = Boolean(alarm);
const value = ref(
  localMinute(alarm?.fireAt || props.task.remindAt || defaultAt),
);
watch(value, (value) => {
  if (explicitKind || !value) return;
  const ms = new Date(value).getTime();
  if (!Number.isFinite(ms)) return;
  kind.value =
    (props.task.endAt && props.task.endAt < ms) || props.task.startAt > ms
      ? "once"
      : "daily";
});
const minutes = ref(alarm?.minutes ?? 15),
  allow = ref(!!alarm?.allowQuiet);
const preview = computed(() =>
  nextAlarm(kind.value, props.task, value.value, minutes.value),
);
const relative = computed(() => kind.value === "start" || kind.value === "end");
async function save(clear = false) {
  if (!clear && !preview.value.at) return;
  const t = s.taskMap.get(props.task.id) || props.task;
  const at = clear ? null : preview.value.at;
  const daily = !t.parentId && kind.value === "daily" && !clear;
  busy.value = true;
  try {
    await api("Update", {
      ...s.command(t),
      title: t.title,
      description: t.description || "",
      date: t.date || (clear ? null : value.value.slice(0, 10)),
      color: t.color || "none",
      postpone: t.postpone || "inherit",
      remindAt: daily ? at : null,
      reminderTime: daily ? value.value.slice(11, 16) : null,
      alarm: {
        kind: clear ? "clear" : kind.value,
        fireAt: at,
        minutes: relative.value ? minutes.value : 0,
        clock: value.value.slice(11, 16),
        allowQuiet: allow.value,
      },
    });
    await s.load();
    if (!clear) await s.requestNotifications();
    emit("close");
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
function outside(e: PointerEvent) {
  if (
    !panel.value?.contains(e.target as Node) &&
    !(e.target as HTMLElement).closest("[data-reminder-trigger]") &&
    !busy.value
  )
    emit("close");
}
function place() {
  const trigger = document.querySelector(
    '[data-reminder-trigger="' + CSS.escape(props.task.id) + '"]',
  );
  if (!panel.value) return;
  if (!trigger) {
    panel.value.style.left =
      Math.max(8, (innerWidth - panel.value.offsetWidth) / 2) + "px";
    panel.value.style.top =
      Math.max(8, (innerHeight - panel.value.offsetHeight) / 2) + "px";
    return;
  }
  const r = trigger.getBoundingClientRect(),
    el = panel.value;
  el.style.left =
    Math.max(
      8,
      Math.min(innerWidth - el.offsetWidth - 8, r.right - el.offsetWidth),
    ) + "px";
  const top =
    r.bottom + el.offsetHeight + 14 <= innerHeight
      ? r.bottom + 6
      : r.top - el.offsetHeight - 6;
  el.style.top =
    Math.max(8, Math.min(top, innerHeight - el.offsetHeight - 8)) + "px";
}
const observer = new ResizeObserver(place);
onMounted(async () => {
  document.addEventListener("pointerdown", outside);
  window.addEventListener("resize", place);
  await nextTick();
  place();
  if (panel.value) observer.observe(panel.value);
  panel.value?.querySelector("input")?.focus();
});
onUnmounted(() => {
  document.removeEventListener("pointerdown", outside);
  window.removeEventListener("resize", place);
  observer.disconnect();
});
</script>
<template>
  <Teleport to="body">
    <div
      ref="panel"
      class="reminder-popover alarm-card"
      v-motion:popover
      role="dialog"
      aria-label="设置任务提醒"
      @pointerdown.stop
      @keydown.esc.stop.prevent="emit('close')"
    >
      <header>
        <strong><Bell :size="14" />设置提醒</strong
        ><button
          class="icon-button"
          aria-label="关闭提醒设置"
          @click="emit('close')"
        >
          <X :size="14" />
        </button>
      </header>
      <div class="segmented">
        <button
          v-for="[id, name] in modes"
          :key="id"
          :class="{ active: kind === id }"
          :aria-pressed="kind === id"
          @click="
            explicitKind = true;
            kind = id;
          "
        >
          {{ name }}
        </button>
      </div>
      <label v-if="relative" class="offset"
        >提前<input
          v-model.number="minutes"
          type="number"
          aria-label="提前分钟数"
          min="0"
          max="527040"
        />分钟</label
      >
      <input
        v-else
        v-model="value"
        type="datetime-local"
        aria-label="提醒时间"
      />
      <div class="alarm-preview" aria-live="polite">
        <span v-if="preview.error">{{ preview.error }}</span>
        <template v-else-if="preview.at"
          ><strong>下一次 {{ stamp(preview.at) }}</strong
          ><small>{{ preview.hint }}</small></template
        >
      </div>
      <label class="check-label"
        ><input v-model="allow" type="checkbox" />安静时段也提醒</label
      >
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <footer>
        <button
          v-if="task.remindAt || task.alarm"
          class="text-button"
          :disabled="busy"
          @click="save(true)"
        >
          移除提醒
        </button>
        <button
          class="button primary"
          :disabled="busy || !!preview.error"
          @click="save()"
        >
          保存提醒
        </button>
      </footer>
    </div>
  </Teleport>
</template>
<style scoped>
.alarm-card {
  position: fixed;
  width: min(302px, calc(100vw - 16px));
  max-height: calc(100vh - 16px);
  overflow: auto;
  padding: 12px;
  display: grid;
  gap: 10px;
}
.alarm-card input {
  margin: 0;
  min-width: 0;
}
.alarm-card input[type="checkbox"] {
  width: 15px;
  height: 15px;
  padding: 0;
  flex: none;
}
.alarm-card .check-label {
  min-width: 0;
  justify-content: flex-start;
}
.alarm-card .segmented {
  margin: 0;
  padding: 3px;
  gap: 1px;
}
.segmented > button {
  padding: 5px 2px;
  font-size: 11px;
}
.offset {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.offset input {
  flex: 1;
  min-width: 0;
}
.alarm-preview {
  font-size: 11px;
  line-height: 1.6;
  color: var(--muted);
}
.alarm-preview strong,
.alarm-preview small {
  display: block;
  font-size: inherit;
}
.alarm-preview strong {
  color: var(--text);
}
.alarm-card footer {
  margin: 0;
  justify-content: space-between;
}
.alarm-card footer .primary {
  margin-left: auto;
}
</style>
