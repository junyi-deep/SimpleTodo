<script setup lang="ts">
import { ref, onMounted, onUnmounted, nextTick } from "vue";
import { useTodo } from "../stores/todo";
import { api } from "../api";
import type { Task } from "../api/types";
import { registerEditorGuard } from "../composables/editorGuard";
import { selectedTitle, type CaptureInput } from "../composables/capture";
import CaptureOptions from "./CaptureOptions.vue";
const props = defineProps<{
  task?: Task;
  date?: string | null;
  afterTask?: Task;
  parentTask?: Task;
  quick?: CaptureInput;
}>();
const emit = defineEmits<{ done: [existingID?: string]; paste: [string] }>();
const s = useTodo(),
  input = ref<HTMLTextAreaElement>(),
  capture = ref<InstanceType<typeof CaptureOptions>>(),
  draft = ref(props.task?.title || selectedTitle(props.quick?.text));
const initialDay = props.afterTask
  ? (s.taskMap.get(props.afterTask.rootId)?.date ?? null)
  : (props.date ?? null);
const child = Boolean(props.parentTask || props.afterTask?.parentId);
const base = props.task ? { ...props.task } : undefined,
  command = base ? s.command(base) : undefined;
const composing = ref(false);
let focusAfter = false,
  savedID = props.task?.id,
  closed = false,
  continueAfterSave = true,
  pending: Promise<boolean> | undefined;
function finish(existingID?: string) {
  if (closed) return;
  closed = true;
  emit("done", existingID);
  if (focusAfter)
    void nextTick(() => {
      const target = savedID
        ? document.querySelector<HTMLElement>(`[data-node="${savedID}"]`)
        : document.querySelector<HTMLElement>('[aria-label="新增待办"]');
      target?.focus();
    });
}
function existing(id: string) {
  if (pending) return;
  continueAfterSave = false;
  finish(id);
  if (!props.quick)
    void nextTick(() =>
      document.dispatchEvent(
        new CustomEvent("todo:locate-task", { detail: id }),
      ),
    );
}
function cancel() {
  continueAfterSave = false;
  focusAfter = !props.quick;
  if (!pending) {
    savedID ||= props.afterTask?.id || props.parentTask?.id;
    finish();
  }
}
async function commit(): Promise<boolean> {
  if (closed) return true;
  if (pending) return pending;
  if (composing.value) return false;
  const options = capture.value?.read();
  if (!base && draft.value.trim() && !options) {
    input.value?.focus();
    return false;
  }
  const title = (options?.title || draft.value).trim().replace(/[\r\n]+/g, " ");
  if (!title || title === base?.title) {
    finish();
    return true;
  }
  const previousIDs = new Set(s.snapshot.tasks.map((t) => t.id));
  pending = (async () => {
    const changed = base
      ? await s.run(() =>
          api<Task[]>("Update", {
            ...command,
            title,
            description: base.description || "",
            date: base.date,
            color: "none",
            postpone: base.postpone || "inherit",
            remindAt: base.remindAt,
            reminderTime: base.reminderTime,
          }),
        )
      : await s.create(
          title,
          props.parentTask ||
            (props.afterTask?.parentId
              ? s.taskMap.get(props.afterTask.parentId)
              : undefined),
          options?.date,
          child || options?.date === initialDay
            ? props.afterTask?.id
            : undefined,
          {
            tags: options?.tags,
            fireAt: options?.fireAt,
            description: props.quick?.text || "",
            sourceUrl: props.quick?.sourceUrl,
          },
        );
    if (changed) {
      if (!base) {
        savedID = changed.find((t: Task) => !previousIDs.has(t.id))?.id;
        if (savedID && !props.quick && s.taskMap.has(savedID))
          s.activeTask = savedID;
        if (options?.tags.some((tag) => !s.tags.some((t) => t.name === tag)))
          void s.metadata().catch((e) => (s.error = String(e)));
        if (options?.fireAt) void s.requestNotifications();
        if (!props.quick && savedID && !s.taskMap.has(savedID)) {
          s.inform(
            options?.date
              ? "已记录到 " + options.date
              : "已存入收集箱，等待整理",
          );
          continueAfterSave = false;
        }
      }
      finish();
      return true;
    }
    await nextTick();
    input.value?.focus();
    return false;
  })();
  try {
    return await pending;
  } finally {
    pending = undefined;
  }
}
function resize() {
  if (input.value) {
    input.value.style.height = "auto";
    input.value.style.height = input.value.scrollHeight + "px";
  }
}
function key(e: KeyboardEvent) {
  if (e.isComposing || composing.value) return;
  if (e.key === "Escape") {
    e.preventDefault();
    e.stopPropagation();
    cancel();
  } else if (e.key === "Tab" && e.shiftKey) {
    if (!base?.parentId && !props.parentTask && !props.afterTask?.parentId)
      return;
    e.preventDefault();
    e.stopPropagation();
    focusAfter = false;
    continueAfterSave = false;
    void commit().then(async (ok) => {
      if (ok && savedID) {
        await nextTick();
        document.dispatchEvent(
          new CustomEvent("todo:outdent-task", {
            detail: { id: savedID },
          }),
        );
      }
    });
  } else if (
    e.key === "Enter" ||
    (e.key === "Tab" && s.boot?.settings.tabEntry === "true")
  ) {
    focusAfter = false;
    e.preventDefault();
    e.stopPropagation();
    void commit().then(async (ok) => {
      if (ok && savedID && continueAfterSave && !props.quick) {
        await nextTick();
        document.dispatchEvent(
          new CustomEvent(e.shiftKey ? "todo:add-child" : "todo:new-sibling", {
            detail: { id: savedID, rootId: s.taskMap.get(savedID)?.rootId },
          }),
        );
      }
    });
  }
}
function paste(e: ClipboardEvent) {
  const text = e.clipboardData?.getData("text/plain") || "";
  if (props.quick) return;
  if (base && text.trim().split(/\r?\n/).length > 1) {
    e.preventDefault();
    emit("paste", text);
    return;
  }
  if (
    !base &&
    !props.parentTask &&
    !props.afterTask?.parentId &&
    text.trim().split(/\r?\n/).length > 1
  ) {
    e.preventDefault();
    finish();
    emit("paste", text);
  }
}
function focusOut(e: FocusEvent) {
  if (
    props.quick ||
    (e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null) ||
    document.querySelector("dialog.quick-entry")
  )
    return;
  void commit();
}
defineExpose({ commit, cancel });
const release = registerEditorGuard(
  () => !closed && draft.value !== (base?.title || ""),
  commit,
);
onUnmounted(release);
onMounted(async () => {
  await nextTick();
  input.value?.focus();
  input.value?.setSelectionRange(draft.value.length, draft.value.length);
  resize();
});
</script>
<template>
  <textarea
    v-if="task"
    ref="input"
    v-sparks
    v-model="draft"
    class="inline-title-input"
    :aria-label="task ? '编辑任务标题' : '新待办标题'"
    placeholder="输入待办事项…"
    maxlength="500"
    rows="1"
    :readonly="s.saving"
    @input="resize"
    @blur="focusOut"
    @keydown="key"
    @paste="paste"
    @compositionstart="composing = true"
    @compositionend="composing = false"
  />
  <div v-else class="capture-draft" @focusout="focusOut">
    <textarea
      ref="input"
      v-sparks
      v-model="draft"
      class="inline-title-input"
      :aria-label="quick ? '快速记录标题' : '新待办标题'"
      placeholder="输入待办事项…"
      maxlength="500"
      rows="1"
      :readonly="s.saving"
      @input="resize"
      @keydown="key"
      @paste="paste"
      @compositionstart="composing = true"
      @compositionend="composing = false"
    />
    <CaptureOptions
      ref="capture"
      :date="initialDay"
      :raw="draft"
      :child="child"
      :from-selection="!!quick?.text"
      @resume="input?.focus()"
      @existing="existing"
      @commit="commit"
    />
  </div>
</template>
<style scoped>
.capture-draft {
  flex: 1;
  min-width: 0;
}
.capture-draft textarea {
  display: block;
}
</style>
