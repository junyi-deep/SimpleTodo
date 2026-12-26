<script setup lang="ts">
import { ref, computed, watch } from "vue";
import { Clock3, X } from "lucide-vue-next";
import { api } from "../api";
import { useTodo } from "../stores/todo";
import { type Task } from "../api/types";
import CustomSelect from "./CustomSelect.vue";
import {
  clock,
  minute,
  keyOf,
  type Availability,
  type CalendarBlock,
  type Meeting,
  meetingSlot,
  overlap,
} from "../composables/calendar";
const props = defineProps<{
  day: string;
  tasks: Task[];
  events: Meeting[];
  hiddenSources: string[];
  blocks: CalendarBlock[];
  initial?: Task;
  minute?: number;
}>();
const emit = defineEmits<{ changed: []; close: [] }>();
const s = useTodo(),
  selected = ref(props.initial?.id || ""),
  start = ref("09:00"),
  end = ref("10:00"),
  error = ref(""),
  free = ref<Availability>(),
  open = ref(!!props.initial);
const pending = computed(() =>
  props.tasks.filter((t) => t.status === "pending"),
);
const current = computed(() =>
  pending.value.find((t) => t.id === selected.value),
);
const block = computed(
  () =>
    current.value &&
    props.blocks.find(
      (b) => b.id === keyOf(current.value!) && b.day === props.day,
    ),
);
const interval = computed(() => ({
  start: minute(start.value),
  end: minute(end.value),
}));
const clashes = computed(() =>
  props.events.filter(
    (e) =>
      !e.free &&
      (e.allDay || overlap(interval.value, meetingSlot(e, props.day))),
  ),
);
const options = computed(() =>
  [...(free.value?.slots || [])].sort(
    (a, b) =>
      Math.abs(a.start - interval.value.start) -
      Math.abs(b.start - interval.value.start),
  ),
);
let rev = 0;
function setStart(a: number, b: number) {
  start.value = clock(Math.min(a, 1438));
  end.value = clock(Math.min(b, 1439));
}
watch(
  [() => props.day, () => (props.events.length ? props.events : null)],
  async () => {
    const id = ++rev;
    try {
      const out = await api<Availability>("CalendarAvailability", props.day);
      if (id === rev) free.value = out;
    } catch (e) {
      error.value = String(e);
    }
  },
  { immediate: true },
);
watch(
  [() => props.initial, () => props.minute],
  () => {
    if (props.initial) {
      open.value = true;
      selected.value = props.initial.id;
    }
    if (props.minute !== undefined) {
      open.value = true;
      setStart(props.minute, props.minute + 60);
    }
  },
  { immediate: true },
);
watch(
  [block, selected],
  () => {
    if (block.value) setStart(block.value.start, block.value.end);
  },
  { immediate: true },
);
function toggle() {
  open.value = !open.value;
  if (!open.value) emit("close");
  else if (!selected.value) selected.value = pending.value[0]?.id || "";
}
async function save(remove: boolean) {
  if (!current.value) return;
  const out = await s.run(() =>
    api("CalendarEdit", {
      ...s.command(current.value!),
      calendar: {
        kind: "block",
        day: props.day,
        block: remove ? null : interval.value,
      },
    }),
  );
  if (out) {
    emit("changed");
    toggle();
  } else error.value = s.error;
}
</script>
<template>
  <section class="slots">
    <button
      class="open-slot"
      :aria-expanded="open"
      aria-label="安排执行时段与查看空闲"
      @click="toggle"
    >
      <Clock3 :size="13" />安排时段<span v-if="free"
        >{{ free.stale ? "缓存 · " : "" }}{{ free.minutes }} 分钟空闲</span
      >
    </button>
    <div v-if="open" class="controls">
      <CustomSelect
        v-if="pending.length"
        v-model="selected"
        aria-label="安排时段的任务"
        searchable
        ><option value="">选择任务</option>
        <option v-for="t in pending" :key="t.id" :value="t.id">
          {{ t.title }}
        </option></CustomSelect
      >
      <div v-if="current" class="time-fields">
        <input type="time" aria-label="执行开始" v-model="start" />–<input
          type="time"
          aria-label="执行结束"
          v-model="end"
        />
      </div>
      <p v-if="current && clashes.length" class="error">
        与
        {{
          clashes
            .map((e) =>
              hiddenSources.includes(e.calendarId)
                ? "已隐藏的忙碌时段"
                : e.title,
            )
            .join("、")
        }}
        冲突，建议改用下列空档。
      </p>
      <span v-if="!pending.length" class="muted"
        >先添加待办，即可安排执行时段。</span
      >
      <div class="ranges">
        <button
          v-for="item in options"
          :key="item.start"
          :disabled="!current"
          @click="
            setStart(
              item.start,
              Math.min(
                item.end,
                item.start + Math.max(15, interval.end - interval.start || 60),
              ),
            )
          "
        >
          {{ clock(item.start) }}–{{ clock(item.end) }}</button
        ><span v-if="free && !options.length" class="muted"
          >工作时间内没有连续空档</span
        >
      </div>
      <p class="error" role="alert" v-if="error">{{ error }}</p>
      <div v-if="current" class="time-fields">
        <button v-if="block" class="button" @click="save(true)">移回全天</button
        ><button
          class="button primary"
          :disabled="
            !start || !end || interval.end <= interval.start || s.saving
          "
          @click="save(false)"
        >
          {{ clashes.length ? "仍安排此时段" : "保存执行时段" }}
        </button>
      </div>
    </div>
  </section>
</template>
<style scoped>
.slots {
  flex-shrink: 0;
  padding: 0 16px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 12px;
  max-height: 45%;
  overflow: auto;
}
.open-slot {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 9px 0;
}
.open-slot span {
  margin-left: auto;
  font-size: 11px;
  color: var(--muted);
}
.controls {
  display: grid;
  gap: 9px;
  padding-bottom: 12px;
}
.time-fields,
.ranges {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}
.time-fields input {
  min-width: 0;
  flex: 1;
  border: 1px solid var(--border);
  padding: 5px 8px;
  border-radius: 5px;
}
.ranges button {
  background: var(--secondary);
  border-radius: 4px;
  padding: 4px 6px;
  font-size: 11px;
}
.time-fields .primary {
  margin-left: auto;
}
</style>
