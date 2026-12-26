<script setup lang="ts">
import { ref, onUnmounted, onMounted, computed } from "vue";
import { useTodo } from "../stores/todo";
import { api, confirmAction } from "../api";
import { delta, startOf, endOf } from "../composables/calendar";
import { registerEditorGuard } from "../composables/editorGuard";
const props = defineProps<{ days: string[] }>(),
  emit = defineEmits<{ close: []; created: [string] }>(),
  s = useTodo(),
  title = ref(""),
  start = ref(props.days[0] || s.date),
  end = ref(props.days.at(-1) || s.date),
  separate = ref(delta(end.value, start.value) + 1 !== props.days.length),
  error = ref(""),
  host = ref<HTMLElement>();
const commandId = crypto.randomUUID();
const duration = computed(() =>
  end.value ? delta(end.value, start.value) + 1 : 0,
);
let saved = false;
const dirty = () => !saved && !!title.value.trim();
const leave = async () =>
  !s.saving && (!dirty() || (await confirmAction("放弃未保存的任务？")));
const release = registerEditorGuard(dirty, leave);
onUnmounted(release);
onMounted(() => host.value?.querySelector("input")?.focus());
async function cancel() {
  if (await leave()) emit("close");
}
async function save() {
  if (
    !title.value.trim() ||
    (!separate.value &&
      (!start.value || (end.value && end.value < start.value)))
  ) {
    error.value = "请填写标题和有效的日期范围";
    return;
  }
  const out = await s.run(() =>
    separate.value
      ? api("CalendarCreateDays", commandId, title.value.trim(), props.days)
      : api("Create", {
          commandId,
          title: title.value.trim(),
          date: start.value,
          color: "none",
          postpone: "inherit",
          span: {
            start: startOf(start.value),
            end: end.value ? endOf(end.value) : null,
          },
        }),
  );
  if (out) {
    saved = true;
    emit("created", separate.value ? props.days[0] : start.value);
  } else error.value = s.error;
}
</script>
<template>
  <section ref="host" class="embedded-task-editor" aria-label="创建范围任务">
    <div class="dialog-body">
      <label class="field"
        ><span>任务标题</span
        ><input
          v-model="title"
          aria-label="任务标题"
          maxlength="500"
          @keydown.enter.prevent="!$event.isComposing && save()"
      /></label>
      <div
        class="scope"
        role="group"
        aria-label="任务覆盖范围"
        v-if="days.length > 1"
      >
        <button :aria-pressed="separate" @click="separate = true">
          仅所选日
        </button>
        <button :aria-pressed="!separate" @click="separate = false">
          连续范围
        </button>
      </div>
      <p class="hint" v-if="separate">
        创建 {{ days.length }} 条独立任务，分别完成。<br />{{ days.join("、") }}
      </p>
      <div class="dates">
        <label class="field"
          ><span>开始日期</span
          ><input
            v-model="start"
            @input="separate = false"
            type="date"
            aria-label="开始日期"
        /></label>
        <label class="field"
          ><span>结束日期（可选）</span
          ><input
            v-model="end"
            @input="separate = false"
            type="date"
            aria-label="结束日期"
            :min="start"
        /></label>
      </div>
      <p class="muted small">
        {{
          separate
            ? "修改起止日期将切换为连续范围。"
            : (end ? "连续 " + duration + " 天，共一项计划。" : "不设截止。") +
              "完成后停止显示后续计划。"
        }}
      </p>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
    </div>
    <footer class="dialog-footer">
      <button class="button" @click="cancel">取消</button>
      <button
        class="button primary"
        :disabled="s.saving || !title.trim()"
        @click="save"
      >
        创建任务
      </button>
    </footer>
  </section>
</template>
<style scoped>
.scope {
  display: flex;
  padding: 3px;
  margin: 12px 0;
  background: var(--secondary);
  border-radius: 7px;
}
.scope button {
  flex: 1;
  padding: 6px;
  text-align: center;
  font-size: 12px;
  color: var(--muted);
}
.scope button[aria-pressed="true"] {
  background: var(--surface);
  box-shadow: 0 1px 4px #0001;
  color: var(--text);
  border-radius: 5px;
}
.dates {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.dates > * {
  min-width: 0;
}
.hint {
  font-size: 12px;
  line-height: 1.65;
  overflow-wrap: anywhere;
  margin: 0 0 12px;
  color: var(--muted);
}
</style>
