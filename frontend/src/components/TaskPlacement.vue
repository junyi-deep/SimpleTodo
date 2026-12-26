<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from "vue";
import { X } from "lucide-vue-next";
import { api, confirmAction } from "../api";
import { useTodo } from "../stores/todo";
import { localMinute as local, useTaskTime } from "../composables/taskTime";
import type { Task } from "../api/types";
import ReminderShift from "./ReminderShift.vue";
import CustomSelect from "./CustomSelect.vue";
import { registerEditorGuard } from "../composables/editorGuard";
import { restoreDialogFocus } from "../composables/dialogFocus";
const props = defineProps<{ task: Task }>(),
  emit = defineEmits<{ close: [] }>(),
  s = useTodo(),
  dialog = ref<HTMLDialogElement>(),
  parent = ref(props.task.parentId || ""),
  busy = ref(false),
  error = ref("");
const { start, end, follow, span, spanChanged, valid } = useTaskTime(
  props.task,
);
const initial = JSON.stringify([
  parent.value,
  start.value,
  end.value,
  follow.value,
]);
const dirty = () =>
  JSON.stringify([parent.value, start.value, end.value, follow.value]) !==
  initial;
const canLeave = async () =>
  !busy.value && (!dirty() || (await confirmAction("放弃未保存的时间设置？")));
const release = registerEditorGuard(dirty, canLeave);
onUnmounted(release);
restoreDialogFocus(props.task.id);
onMounted(() => dialog.value?.showModal());
const candidates = computed(() =>
  s.snapshot.tasks.filter(
    (t) =>
      t.rootId === props.task.rootId && t.id !== props.task.id && !isChild(t),
  ),
);
function isChild(t: Task) {
  let p = t.parentId;
  while (p) {
    if (p === props.task.id) return true;
    p = s.taskMap.get(p)?.parentId || null;
  }
  return false;
}
async function cancel() {
  if (await canLeave()) emit("close");
}
const expectedVersion = s.command(props.task).expectedVersion;
async function save() {
  if (!valid.value) {
    error.value = "请选择有效的起止时间";
    return;
  }
  const parentChanged =
    props.task.parentId && parent.value !== props.task.parentId;
  if (!spanChanged.value && !parentChanged) {
    emit("close");
    return;
  }
  busy.value = true;
  try {
    const c = { ...s.command(props.task), expectedVersion };
    if (parentChanged)
      await api("Reparent", {
        ...c,
        parentId: parent.value,
        span: spanChanged.value ? span.value : null,
      });
    else
      await api(
        "SetTaskSpan",
        { ...c, span: span.value },
        span.value.start,
        span.value.end,
      );
    await s.load();
    emit("close");
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <Teleport to="body"
    ><dialog
      ref="dialog"
      v-motion
      class="task-settings-dialog task-placement-dialog"
      aria-label="调整任务时间"
      @cancel.prevent="cancel"
      @keydown.esc.stop.prevent="cancel"
    >
      <header class="dialog-header">
        <strong>调整任务时间</strong
        ><button
          class="icon-button"
          aria-label="关闭时间设置"
          :disabled="busy"
          @click="cancel"
        >
          <X :size="16" />
        </button>
      </header>
      <div class="dialog-body">
        <p class="placement-task-title">{{ task.title }}</p>
        <label v-if="task.parentId" class="field"
          ><span>父任务</span
          ><CustomSelect v-model="parent" aria-label="父任务"
            ><option v-for="t in candidates" :key="t.id" :value="t.id">
              {{ t.title }}
            </option></CustomSelect
          ></label
        >
        <label class="plan-follow" v-if="task.parentId"
          ><input type="checkbox" v-model="follow" />跟随父任务时间</label
        >
        <template v-if="!follow"
          ><label class="field"
            ><span>开始时间</span
            ><input
              v-model="start"
              aria-label="开始时间"
              type="datetime-local" /></label
          ><label class="field"
            ><span>结束时间（可选）</span
            ><input
              v-model="end"
              aria-label="结束时间"
              type="datetime-local"
              :min="start"
          /></label>
          <p class="muted small">
            {{
              task.parentId
                ? "独立时间仅在父任务的日期范围内生效。"
                : "留空结束时间时，任务会持续显示到完成。"
            }}
          </p></template
        >
        <p
          class="plan-extension"
          v-if="task.status === 'pending' && task.extendedUntil && !spanChanged"
        >
          已自动延期至 {{ local(task.extendedUntil).replace("T", " ") }}
        </p>
        <ReminderShift :task="task" :start="start" :end="end" />
        <p v-if="error" class="error" role="alert">{{ error }}</p>
      </div>
      <footer class="dialog-footer">
        <button class="button" :disabled="busy" @click="cancel">取消</button
        ><button class="button primary" :disabled="busy" @click="save">
          确认调整
        </button>
      </footer>
    </dialog></Teleport
  >
</template>
