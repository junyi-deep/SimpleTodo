<script setup lang="ts">
import { Bell } from "lucide-vue-next";
import type { Task } from "../api/types";
import type { ReminderDraft } from "../composables/taskReminder";
import { localMinute } from "../composables/taskTime";
import { stamp } from "../composables/timeTools";
import CustomSelect from "./CustomSelect.vue";
import ReminderShift from "./ReminderShift.vue";
const draft = defineModel<ReminderDraft>({ required: true });
const props = defineProps<{
  task: Task;
  start: string;
  end: string;
  changed: boolean;
  preview: { at?: number; hint?: string; error?: string };
}>();
function switchTo(kind: ReminderDraft["kind"]) {
  const at = Math.max(
    new Date(props.start).getTime() || 0,
    Date.now() + 3600000,
  );
  const limit = new Date(props.end).getTime();
  const next =
    kind === "daily" && limit > Date.now() + 60000 ? Math.min(limit, at) : at;
  draft.value = {
    ...draft.value,
    kind,
    value: draft.value.value || localMinute(next),
  };
}
</script>
<template>
  <div class="editor-reminder">
    <div class="field">
      <span><Bell :size="14" />提醒</span>
      <div class="reminder-fields">
        <CustomSelect
          aria-label="提醒方式"
          :model-value="draft.kind"
          @update:model-value="switchTo"
        >
          <option value="">不提醒</option>
          <option value="once">仅一次</option>
          <option value="daily">每日</option>
          <option value="start">开始前</option>
          <option value="end">截止前</option>
        </CustomSelect>
        <label
          v-if="draft.kind === 'start' || draft.kind === 'end'"
          class="reminder-offset"
        >
          <input
            v-model.number="draft.minutes"
            type="number"
            aria-label="提前分钟数"
            min="0"
            max="527040"
          />分钟
        </label>
        <input
          v-else-if="draft.kind"
          v-model="draft.value"
          type="datetime-local"
          aria-label="提醒时间"
        />
      </div>
    </div>
    <template v-if="draft.kind">
      <label class="check-label"
        ><input
          type="checkbox"
          v-model="draft.allowQuiet"
        />安静时段也提醒</label
      >
      <div v-if="changed" aria-live="polite" class="muted small">
        <span v-if="preview.error">{{ preview.error }}</span>
        <template v-else-if="preview.at"
          >下一次 {{ stamp(preview.at) }} · {{ preview.hint }}</template
        >
      </div>
      <ReminderShift v-else :task="task" :start="start" :end="end" />
    </template>
  </div>
</template>
<style scoped>
.reminder-fields,
.reminder-offset {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
  font-size: 12px;
}
.reminder-fields > :first-child {
  flex: 1 1 94px;
}
.reminder-fields > :nth-child(2) {
  flex: 2 1 174px;
}
.reminder-offset input {
  flex: 1;
  min-width: 0;
}
.editor-reminder .check-label {
  justify-content: flex-start;
  gap: 6px;
  margin: 5px 0;
  font-size: 11px;
}
.editor-reminder .field {
  margin-bottom: 6px;
}
</style>
