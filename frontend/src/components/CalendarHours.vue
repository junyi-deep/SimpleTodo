<script setup lang="ts">
import { ref, computed, onMounted } from "vue";
import { type Task, parseDay } from "../api/types";
import {
  type Meeting,
  type CalendarBlock,
  keyOf,
  meetingSlot,
  overlapLanes,
  clock,
  eventClock,
} from "../composables/calendar";
const props = defineProps<{
  days: string[];
  tasks: Map<string, Task[]>;
  events: Map<string, Meeting[]>;
  blocks: CalendarBlock[];
  today?: string;
}>();
const emit = defineEmits<{
  select: [string];
  event: [Meeting];
  edit: [Task];
  slot: [string, Task | undefined, number?];
  drop: [DragEvent, string];
}>();
const viewport = ref<HTMLElement>();
const layout = computed(() =>
  props.days.map((day) => {
    const times = new Map(
      props.blocks.filter((b) => b.day === day).map((b) => [b.id, b]),
    );
    const tasks = props.tasks.get(day) || [],
      events = props.events.get(day) || [];
    const appointments = events
      .filter((e) => !e.allDay)
      .map((event) => ({ ...meetingSlot(event, day), event, task: undefined }));
    const blocks = tasks
      .filter((t) => times.has(keyOf(t)))
      .map((task) => ({ ...times.get(keyOf(task))!, task, event: undefined }));
    return {
      day,
      allTasks: tasks.filter((t) => !times.has(keyOf(t))),
      allEvents: events.filter((e) => e.allDay),
      lanes: overlapLanes([...appointments, ...blocks]),
    };
  }),
);
onMounted(() => {
  if (viewport.value) viewport.value.scrollTop = 8 * 56;
});
function choose(day: string, e: MouseEvent) {
  const y =
    e.clientY - (e.currentTarget as HTMLElement).getBoundingClientRect().top;
  emit("slot", day, undefined, Math.min(1425, Math.floor(y / 14) * 15));
}
</script>
<template>
  <div class="hour-grid" :style="{ '--n': days.length }">
    <div class="cap">
      <span>全天</span>
      <div
        class="top"
        v-for="entry in layout"
        :key="entry.day"
        @dragover.prevent
        @drop="emit('drop', $event, entry.day)"
      >
        <button
          class="date"
          :class="{ today: today === entry.day }"
          :aria-label="entry.day"
          @click="emit('select', entry.day)"
        >
          周{{ "日一二三四五六"[parseDay(entry.day).getDay()] }}
          {{ Number(entry.day.slice(-2)) }}
        </button>
        <button
          v-for="ev in entry.allEvents"
          :key="ev.id"
          class="all meeting"
          @click="emit('event', ev)"
        >
          {{ ev.title }}
        </button>
        <button
          v-for="t in entry.allTasks"
          :key="t.id"
          class="all"
          :title="'安排时段 ' + t.title"
          @click="emit('slot', entry.day, t)"
        >
          {{ t.title }}
        </button>
      </div>
    </div>
    <div ref="viewport" class="hour-scroll">
      <div class="body">
        <div class="ticks">
          <span v-for="i in 24" :key="i">{{ clock((i - 1) * 60) }}</span>
        </div>
        <div
          class="hour-day"
          v-for="entry in layout"
          :key="entry.day"
          @click.self="choose(entry.day, $event)"
          @dragover.prevent
          @drop="emit('drop', $event, entry.day)"
        >
          <button
            v-for="{ slot, lane, group } in entry.lanes"
            :key="slot.task?.id || slot.event?.id"
            class="interval"
            :class="{ meeting: slot.event }"
            :style="{
              left: (lane * 100) / group.width + '%',
              width: 100 / group.width + '%',
              top: (slot.start / 60) * 56 + 'px',
              height:
                Math.max(16, ((slot.end - slot.start) / 60) * 56 - 1) + 'px',
            }"
            :title="
              clock(slot.start) +
              ' – ' +
              clock(slot.end) +
              ' ' +
              (slot.event?.title || slot.task?.title)
            "
            @click.stop="
              slot.event
                ? emit('event', slot.event)
                : emit('slot', entry.day, slot.task)
            "
          >
            <small>{{ clock(slot.start) }}–{{ clock(slot.end) }}</small
            ><span>{{ slot.event?.title || slot.task?.title }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
<style scoped>
.hour-grid {
  min-height: 0;
  display: flex;
  flex: 1;
  flex-direction: column;
  border: 1px solid var(--border);
  border-radius: 8px;
  overflow: hidden;
  font-size: 11px;
}
.cap,
.body {
  display: grid;
  grid-template-columns: 44px repeat(var(--n), minmax(0, 1fr));
}
.cap {
  flex-shrink: 0;
  background: var(--inset);
  border-bottom: 1px solid var(--border);
  max-height: 132px;
  overflow: auto;
}
.cap > span {
  padding: 8px;
  color: var(--muted);
}
.top {
  display: flex;
  flex-direction: column;
  padding: 0 4px 4px;
  gap: 3px;
  border-left: 1px solid var(--border-subtle);
}
.date {
  position: sticky;
  top: 0;
  color: var(--text);
  background: var(--inset);
  padding: 7px 0;
}
.date.today {
  color: var(--calendar-blue);
  font-weight: 650;
}
.hour-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
.body {
  height: 1344px;
}
.hour-day {
  position: relative;
  background: repeating-linear-gradient(
    to bottom,
    transparent 0 55px,
    var(--border-subtle) 55px 56px
  );
  border-left: 1px solid var(--border-subtle);
  cursor: crosshair;
}
.ticks span {
  display: block;
  height: 56px;
  text-align: center;
  font-size: 10px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.interval,
.all {
  overflow: hidden;
  border-radius: 4px;
  color: white;
  background: var(--calendar-blue);
  padding: 2px 5px;
  display: flex;
  flex-direction: column;
  font-size: 11px;
  text-align: left;
}
.all {
  white-space: nowrap;
  text-overflow: ellipsis;
  display: block;
  text-align: left;
}
.interval {
  position: absolute;
  border-right: 1px solid var(--surface);
  gap: 3px;
}
.meeting {
  background: var(--secondary);
  color: var(--text);
  border-left: 2px solid var(--border-strong);
}
.interval small {
  font-size: 10px;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.interval:hover,
.all:hover {
  filter: brightness(1.08);
}
</style>
