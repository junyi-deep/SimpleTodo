<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed, nextTick } from "vue";
import { X, CalendarDays, AlignLeft } from "lucide-vue-next";
import {
  outline,
  selectedLines,
  type OutlineLine,
} from "../composables/outline";
import OutlineEditor from "./OutlineEditor.vue";
import { ListTree, Maximize2, Minimize2 } from "lucide-vue-next";
import RelatedNotes from "./review/RelatedNotes.vue";
import PlanHistory from "./PlanHistory.vue";
import TaskAttachments from "./TaskAttachments.vue";
import {
  ExternalLink,
  Clock3,
  Link2,
  Hourglass,
  ChevronDown,
} from "lucide-vue-next";
import TaskReminder from "./TaskReminder.vue";
import {
  reminderDraft,
  reminderText,
  useTaskReminder,
} from "../composables/taskReminder";
import CustomSelect from "./CustomSelect.vue";
import { api, confirmAction, previewMode } from "../api";
import { useTodo } from "../stores/todo";
import { localMinute as local, useTaskTime } from "../composables/taskTime";
import type { Task } from "../api/types";
import { registerEditorGuard } from "../composables/editorGuard";
import { restoreDialogFocus } from "../composables/dialogFocus";
const descriptionOf = (t: Task) =>
  t.parentId ? t.details?.description || "" : t.description || "";
const props = defineProps<{
    task: Task;
    embedded?: boolean;
    pastedLines?: string;
  }>(),
  emit = defineEmits<{ close: [] }>(),
  s = useTodo(),
  dialog = ref<HTMLDialogElement>(),
  title = ref(props.task.title),
  description = ref(descriptionOf(props.task)),
  expandedDescription = ref(false),
  files = ref<InstanceType<typeof TaskAttachments>>(),
  estimate = ref<number | string>(props.task.details?.estimate || ""),
  waiting = ref(props.task.details?.waitingFor || ""),
  followUp = ref(props.task.details?.followUp || ""),
  source = ref(props.task.details?.sourceUrl || ""),
  postpone = ref(props.task.postpone || "inherit"),
  error = ref(""),
  busy = ref(false),
  latest = ref<Task | null>(null),
  version = ref(
    s.taskMap.get(props.task.rootId)?.version || props.task.version,
  );
const allowedDepth = 3 - s.taskDepth(props.task);
const lines = ref<OutlineLine[]>([]);
function split(text: string) {
  if (allowedDepth < 0) {
    error.value = "已达 5 层上限，无法继续拆分";
    return;
  }
  lines.value = outline(text, allowedDepth);
}
if (props.pastedLines) split(props.pastedLines);
const steps = computed(() => selectedLines(lines.value));
const base = ref({ ...props.task });
const { start, end, follow, span, spanChanged, valid } = useTaskTime(base);
const { reminder, alarmPreview, alarmChanged, alarmCommand } = useTaskReminder(
  base,
  span,
  spanChanged,
);
const detailsChanged = computed(
  () =>
    files.value?.dirty ||
    Number(estimate.value) !== (base.value.details?.estimate || 0) ||
    waiting.value !== (base.value.details?.waitingFor || "") ||
    followUp.value !== (base.value.details?.followUp || "") ||
    source.value !== (base.value.details?.sourceUrl || "") ||
    (base.value.parentId && description.value !== descriptionOf(base.value)),
);
async function visitSource() {
  try {
    const url = new URL(source.value);
    if (
      !["http:", "https:"].includes(url.protocol) ||
      url.username ||
      url.password
    )
      throw Error("请检查来源链接");
    if (previewMode) window.open(url.href, "_blank", "noopener,noreferrer");
    else await api("OpenExternal", url.href);
  } catch (e) {
    error.value = String(e);
  }
}
const state = () =>
  JSON.stringify([
    title.value,
    description.value,
    postpone.value,
    follow.value,
    start.value,
    end.value,
    reminder.value,
  ]);
let initial = state();
const dirty = () =>
  !!steps.value.length || state() !== initial || !!detailsChanged.value;
async function canLeave() {
  return (
    !busy.value && (!dirty() || (await confirmAction("放弃未保存的修改？")))
  );
}
const release = registerEditorGuard(dirty, canLeave);
onUnmounted(release);
restoreDialogFocus(props.task.id);
onMounted(() => {
  if (!props.embedded) dialog.value?.showModal();
  dialog.value?.querySelector("input")?.focus();
});
async function cancel() {
  if (await canLeave()) emit("close");
}
async function save(addChild = false) {
  if (!title.value.trim() || !valid.value) {
    error.value = "请填写标题和有效的起止时间";
    return;
  }
  if (alarmChanged.value && alarmPreview.value.error) {
    error.value = alarmPreview.value.error;
    return;
  }
  busy.value = true;
  error.value = "";
  try {
    const details = detailsChanged.value
      ? {
          version: base.value.details?.version || 0,
          description: description.value,
          estimate: Number(estimate.value) || 0,
          waitingFor: waiting.value.trim(),
          followUp: waiting.value.trim() ? followUp.value : "",
          sourceUrl: source.value.trim(),
          ...(await files.value?.changes()),
        }
      : undefined;
    await api("Update", {
      details,
      lines: steps.value.map(({ title, depth }) => ({ title, depth })),
      ...s.command(props.task),
      expectedVersion: version.value,
      title: title.value.trim(),
      description: description.value,
      date: base.value.date,
      color: "none",
      postpone: postpone.value,
      ...alarmCommand.value,
      span: spanChanged.value ? span.value : null,
    });
    if (alarmChanged.value && reminder.value.kind && !follow.value)
      await s.requestNotifications();
    if (steps.value.length) {
      s.inform("已新增 " + steps.value.length + " 个步骤");
      lines.value = [];
      await s.saveExpansion({ [props.task.id]: true });
    }
    initial = state();
    await s.load();
    emit("close");
    if (addChild) {
      await nextTick();
      document.dispatchEvent(
        new CustomEvent("todo:add-child", {
          detail: { id: props.task.id, rootId: props.task.rootId },
        }),
      );
    }
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
const resolvedVersion = ref(""),
  conflicts = ref<
    {
      label: string;
      remote: string;
      local: string;
      pick: boolean;
      apply: () => void;
    }[]
  >([]);
async function latestVersion() {
  try {
    const tree = await api<Task[]>("ReadTree", props.task.rootId);
    const other = tree.find((t) => t.id === props.task.id);
    if (!other) throw Error("任务已删除，草稿仍保留在此处");
    latest.value = other;
    resolvedVersion.value = tree[0].version;
    const old = base.value;
    conflicts.value = [];
    function compare(
      label: string,
      original: string,
      current: string,
      remote: string,
      apply: () => void,
    ) {
      if (remote !== original && remote !== current)
        conflicts.value.push({
          label,
          local: current,
          remote,
          pick: current === original,
          apply,
        });
    }
    compare(
      "标题",
      old.title,
      title.value,
      other.title,
      () => (title.value = other.title),
    );
    compare(
      "描述",
      descriptionOf(old),
      description.value,
      descriptionOf(other),
      () => (description.value = descriptionOf(other)),
    );
    compare(
      "延期",
      old.postpone || "inherit",
      postpone.value,
      other.postpone || "inherit",
      () => (postpone.value = other.postpone || "inherit"),
    );
    compare(
      "提醒",
      reminderText(reminderDraft(old)),
      reminderText(reminder.value),
      reminderText(reminderDraft(other)),
      () => (reminder.value = reminderDraft(other)),
    );
    const plan = (t: Task) =>
      [
        t.followParent ? "跟随" : "独立",
        local(t.startAt),
        t.plannedEnd ? local(t.plannedEnd) : "",
      ].join(" ");
    compare(
      "时间",
      plan(old),
      [follow.value ? "跟随" : "独立", start.value, end.value].join(" "),
      plan(other),
      () => {
        follow.value = !!other.followParent;
        start.value = local(other.startAt);
        end.value = other.plannedEnd ? local(other.plannedEnd) : "";
      },
    );
    if (other.details?.version !== old.details?.version) {
      for (const file of (await files.value?.compareFiles()) || []) {
        compare(file.label, file.original, file.local, file.remote, file.apply);
      }
    }
    for (const [key, label, field] of [
      ["estimate", "预计分钟", estimate],
      ["waitingFor", "等待", waiting],
      ["followUp", "跟进日期", followUp],
      ["sourceUrl", "来源", source],
    ] as const) {
      const value = (t: Task) => String(t.details?.[key] || "");
      compare(
        label,
        value(old),
        String(field.value),
        value(other),
        () => (field.value = value(other)),
      );
    }
  } catch (e) {
    error.value = String(e);
  }
}
async function rebase() {
  if (
    !latest.value ||
    !(await confirmAction("采用已勾选的更改，保留其余草稿并重新提交？"))
  )
    return;
  for (const choice of conflicts.value) if (choice.pick) choice.apply();
  version.value = resolvedVersion.value;
  base.value = latest.value;
  latest.value = null;
  await save();
}
</script>
<template>
  <component
    :is="embedded ? 'section' : 'dialog'"
    ref="dialog"
    v-motion
    :class="embedded ? 'embedded-task-editor' : 'task-settings-dialog'"
    aria-label="任务详情"
    @paste="files?.paste($event)"
    @dragover="
      ($event as DragEvent).dataTransfer?.types.includes('Files') &&
      $event.preventDefault()
    "
    @drop="files?.drop($event)"
    @cancel.prevent="cancel"
    @keydown.esc.stop.prevent="cancel"
  >
    <header class="dialog-header">
      <strong>任务详情</strong
      ><button
        class="icon-button"
        aria-label="关闭任务详情"
        :disabled="busy"
        @click="cancel"
      >
        <X :size="16" />
      </button>
    </header>
    <div class="dialog-body">
      <input
        v-model="title"
        class="task-editor-title"
        aria-label="任务标题"
        maxlength="500"
        @keydown.meta.enter.prevent="save()"
      />
      <div class="field description-field">
        <div class="description-bar">
          <label for="task-description"><AlignLeft :size="14" />描述</label>
          <small v-if="expandedDescription"
            >{{ description.length.toLocaleString() }} / 20,000</small
          >
          <button
            type="button"
            class="icon-button"
            :aria-expanded="expandedDescription"
            :aria-label="expandedDescription ? '收起描述' : '展开描述'"
            @click="expandedDescription = !expandedDescription"
          >
            <Minimize2 v-if="expandedDescription" :size="13" /><Maximize2
              v-else
              :size="13"
            />
          </button>
        </div>
        <textarea
          id="task-description"
          :class="{ expanded: expandedDescription }"
          v-model="description"
          aria-label="描述"
          rows="4"
          placeholder="记录背景、步骤或验收条件…"
          maxlength="20000"
        />
      </div>
      <div
        class="split-steps"
        v-if="
          lines.length ||
          (allowedDepth >= 0 && description.trim().includes('\n'))
        "
      >
        <button
          class="text-button"
          v-if="!lines.length"
          @click="split(description)"
        >
          <ListTree :size="14" />从描述拆分子任务
        </button>
        <template v-else
          ><div class="split-head">
            <small>保存时新增 {{ steps.length }} 个步骤，保留原描述</small
            ><button class="text-button" @click="lines = []">取消拆分</button>
          </div>
          <OutlineEditor v-model="lines" :max-depth="allowedDepth"
        /></template>
      </div>
      <TaskAttachments ref="files" :logical-id="task.logicalId || task.id" />
      <RelatedNotes :task="task" />
      <details
        class="task-context"
        :open="
          !!(
            task.details?.sourceUrl ||
            task.details?.waitingFor ||
            task.details?.estimate
          )
        "
      >
        <summary aria-label="展开或收起耗时、来源和跟进">
          <ChevronDown :size="13" />耗时、来源和跟进
        </summary>
        <div class="form-grid">
          <label class="field"
            ><span><Clock3 :size="13" />预计分钟</span
            ><input
              v-model.number="estimate"
              type="number"
              min="0"
              max="525600"
              step="1"
              placeholder="未估时"
          /></label>
          <label class="field"
            ><span><Hourglass :size="13" />等待谁或什么</span
            ><input
              v-model="waiting"
              placeholder="填写后暂停待办"
              maxlength="200"
          /></label>
          <label v-if="waiting.trim()" class="field"
            ><span>跟进日期</span><input v-model="followUp" type="date"
          /></label>
        </div>
        <div class="link-line">
          <label class="field"
            ><span><Link2 :size="13" />来源链接</span
            ><input
              type="url"
              v-model="source"
              placeholder="https://"
              maxlength="4096"
          /></label>
          <button
            v-if="source"
            class="icon-button"
            aria-label="打开来源链接"
            @click="visitSource"
          >
            <ExternalLink :size="14" />
          </button>
        </div>
      </details>
      <PlanHistory :task="task" />
      <label class="plan-follow" v-if="task.parentId"
        ><input type="checkbox" v-model="follow" />跟随父任务时间</label
      >
      <div class="form-grid" v-if="!follow">
        <label class="field"
          ><span><CalendarDays :size="14" />开始时间</span
          ><input
            v-model="start"
            type="datetime-local"
            aria-label="开始时间"
            required /></label
        ><label class="field"
          ><span>结束时间（可选）</span
          ><input
            v-model="end"
            type="datetime-local"
            aria-label="结束时间"
            :min="start"
        /></label>
      </div>
      <p v-if="!follow" class="muted small">
        {{
          task.parentId
            ? "独立时间仅在父任务的日期范围内生效。"
            : "留空结束时间，任务将持续显示到完成。"
        }}
      </p>
      <template v-if="!task.parentId"
        ><label class="field"
          ><span>自动延期</span
          ><CustomSelect v-model="postpone" aria-label="自动延期"
            ><option value="inherit">跟随全局设置</option>
            <option value="on">开启</option>
            <option value="off">关闭</option></CustomSelect
          ></label
        ></template
      >
      <TaskReminder
        v-if="!follow && base.status === 'pending'"
        v-model="reminder"
        :task="base"
        :preview="alarmPreview"
        :changed="alarmChanged"
        :start="start"
        :end="end"
      />
      <p class="muted small">
        创建：{{ new Date(task.createdAt).toLocaleString("zh-CN")
        }}<br />更新：{{ new Date(task.updatedAt).toLocaleString("zh-CN")
        }}<template v-if="task.completedAt"
          ><br />完成：{{
            new Date(task.completedAt).toLocaleString("zh-CN")
          }}</template
        >
      </p>
      <p
        class="plan-extension"
        v-if="task.status === 'pending' && task.extendedUntil && !spanChanged"
      >
        已自动延期至 {{ local(task.extendedUntil).replace("T", " ") }}
      </p>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <div v-if="latest" class="conflict-fields">
        <strong>勾选使用另一窗口的内容</strong>
        <label v-for="item in conflicts" :key="item.label"
          ><input v-model="item.pick" type="checkbox" /><span
            >{{ item.label }} · 另一窗口 {{ item.remote || "未设置" }}<br />草稿
            {{ item.local || "未设置" }}</span
          ></label
        >
        <p v-if="!conflicts.length">其他字段已变动，保留当前草稿。</p>
      </div>
      <div v-if="error.includes('CONFLICT')" class="inline-actions">
        <button class="button" @click="latestVersion">查看最新版本</button
        ><button v-if="latest" class="button" @click="rebase">
          基于最新版本重试
        </button>
      </div>
    </div>
    <footer class="dialog-footer">
      <button class="button" :disabled="busy" @click="cancel">取消</button
      ><button
        class="button primary"
        :disabled="busy || !title.trim()"
        @click="save()"
      >
        保存修改
      </button>
    </footer></component
  >
</template>

<style scoped>
.task-context {
  padding-bottom: 10px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--border-subtle);
}
.task-context summary {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
  list-style: none;
}
.task-context summary::-webkit-details-marker {
  display: none;
}
.task-context:not([open]) summary svg {
  transform: rotate(-90deg);
}
.task-context[open] summary {
  margin-bottom: 8px;
}
.task-context .field {
  min-width: 0;
}
.link-line {
  display: flex;
  gap: 6px;
  align-items: center;
}
.link-line .field {
  flex: 1;
}
.conflict-fields {
  background: var(--inset);
  font-size: 12px;
  padding: 10px;
  border-radius: 8px;
  overflow-wrap: anywhere;
}
.conflict-fields label {
  display: flex;
  align-items: start;
  gap: 8px;
  margin-block: 5px;
}

.description-bar,
.description-bar label {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 12px;
}
.description-bar label {
  margin-right: auto;
}
.description-bar .icon-button {
  width: 21px;
  height: 21px;
}
.field.description-field textarea.expanded {
  height: clamp(170px, 45vh, 560px);
  max-height: none;
}

.split-steps {
  margin: 2px 0 9px;
}
.split-head,
.split-steps button {
  display: flex;
  align-items: center;
  gap: 5px;
  justify-content: space-between;
}
.split-head {
  margin-bottom: 5px;
  color: var(--muted);
}
</style>
