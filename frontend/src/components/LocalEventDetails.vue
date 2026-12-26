<script setup lang="ts">
import { ref, onMounted, nextTick } from "vue";
import { X, Clock3, MapPin } from "lucide-vue-next";
import { restoreDialogFocus } from "../composables/dialogFocus";
import { type Meeting, stamp, dateOf } from "../composables/calendar";
import { useTodo } from "../stores/todo";
import { api } from "../api";
import { shiftDay } from "../api/types";
const props = defineProps<{ event: Meeting }>();
const emit = defineEmits<{ close: []; created: [] }>();
const dialog = ref<HTMLDialogElement>(),
  s = useTodo(),
  kind = ref(""),
  title = ref(""),
  date = ref(""),
  error = ref("");
const command = crypto.randomUUID();
restoreDialogFocus();
onMounted(() => {
  dialog.value?.showModal();
  dialog.value?.querySelector<HTMLButtonElement>("button")?.focus();
});
async function start(v: string) {
  const e = props.event;
  kind.value = v;
  title.value =
    (v === "before" ? "准备" : "跟进") +
    " · " +
    e.title +
    " " +
    (e.allDay
      ? dateOf(v === "before" ? e.start : e.end - 1)
      : stamp(v === "before" ? e.start : e.end));
  date.value = dateOf(v === "before" ? e.start : e.end - 1);
  await nextTick();
  dialog.value?.querySelector("input")?.focus();
}
async function save() {
  const out = await s.run(() =>
    api("CalendarEdit", {
      commandId: command,
      title: title.value.trim(),
      date: date.value,
      color: "none",
      postpone: "inherit",
      calendar: { kind: "link", anchor: kind.value, event: props.event.id },
    }),
  );
  if (out) {
    emit("created");
    emit("close");
    s.inform("已创建关联待办");
  } else error.value = s.error;
}
</script>
<template>
  <Teleport to="body"
    ><dialog
      ref="dialog"
      v-motion
      class="task-settings-dialog local-event-details"
      aria-label="本机日程详情"
      @pointerdown.stop
      @cancel.prevent="emit('close')"
      @keydown.esc.stop.prevent="emit('close')"
    >
      <header class="dialog-header">
        <strong>本机日程 · 只读</strong
        ><button
          class="icon-button"
          aria-label="关闭本机日程"
          @click="emit('close')"
        >
          <X :size="16" />
        </button>
      </header>
      <div class="dialog-body">
        <h2>{{ event.title }}</h2>
        <p>
          <Clock3 :size="14" />{{
            event.allDay
              ? dateOf(event.start) + " 至 " + dateOf(event.end - 1) + " · 全天"
              : stamp(event.start) + " – " + stamp(event.end) + " · 本机"
          }}
        </p>
        <p
          class="muted"
          v-if="!event.allDay && event.zone && event.originStart"
        >
          {{ event.originStart }} – {{ event.originEnd }} · {{ event.zone }}
        </p>
        <p v-if="event.location"><MapPin :size="14" />{{ event.location }}</p>
        <small class="muted">请在 Outlook 或系统日历中修改原日程。</small>
        <div v-if="kind" class="capture">
          <label class="field"
            ><span>待办标题</span><input v-model="title" maxlength="500"
          /></label>
          <label class="field"
            ><span>计划日期</span><input v-model="date" type="date"
          /></label>
          <p class="error" role="alert" v-if="error">{{ error }}</p>
        </div>
      </div>
      <footer class="dialog-footer">
        <template v-if="!kind"
          ><button class="button" @click="start('before')">会前准备</button
          ><button class="button" @click="start('after')">
            会后跟进
          </button></template
        >
        <template v-else
          ><button class="button" @click="kind = ''">取消</button
          ><button
            class="button primary"
            :disabled="s.saving || !title.trim() || !date"
            @click="save"
          >
            创建待办
          </button></template
        >
      </footer>
    </dialog></Teleport
  >
</template>
<style scoped>
.dialog-body {
  overflow-wrap: anywhere;
}
.dialog-body p {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
}
.dialog-body svg {
  flex-shrink: 0;
  color: var(--muted);
}
.capture {
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--border);
}
</style>
