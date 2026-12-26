<script setup lang="ts">
import { computed } from "vue";
import { Bell } from "lucide-vue-next";
import type { Task } from "../api/types";
import { stamp } from "../composables/timeTools";
const props = defineProps<{ task: Task; start: string; end: string }>();
const hint = computed(() => {
  const a = props.task.alarm;
  if (!a && !props.task.remindAt) return "";
  if (a?.kind === "once") return "仅本次提醒仍为 " + stamp(a.fireAt);
  if (!a || a.kind === "daily")
    return "每天 " + (a?.clock || props.task.reminderTime) + "，随日期范围调整";
  const relative = a.kind === "start" ? props.start : props.end;
  if (!relative) return "没有截止时间，截止前提醒将暂停";
  const at = new Date(relative).getTime() - a.minutes * 60000;
  return Number.isFinite(at)
    ? at < Date.now()
      ? "调整后提醒已过期"
      : "提醒将移至 " + stamp(at)
    : "";
});
</script>
<template>
  <small v-if="hint" class="reminder-shift"
    ><Bell :size="12" />{{ hint }}</small
  >
</template>
<style scoped>
.reminder-shift {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--muted);
  margin: 5px 0 8px;
}
</style>
