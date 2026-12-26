<script setup lang="ts">
import { siblingSelection } from "../composables/siblingMove";
import {
  startTaskDrag,
  cancelTaskDrag,
  taskDropProjection,
  taskDropPlacement,
} from "../composables/taskDrag";
onUnmounted(cancelTaskDrag);
import { reveal, leave, cancelMotion } from "../composables/motion";
import { computed, ref, nextTick, onMounted, onUnmounted, watch } from "vue";
import {
  ChevronRight,
  GripVertical,
  ArrowUp,
  ArrowDown,
  Bell,
  CalendarDays,
  Trash2,
  Pencil,
  FileText,
  Paperclip,
  Hourglass,
  Link2,
  Clock3,
  Tag as TagIcon,
  Check,
} from "lucide-vue-next";
import TagPopover from "./TagPopover.vue";
import { tagStyle } from "../composables/tags";
import InlineTitle from "./InlineTitle.vue";
import { canLeaveEditor } from "../composables/editorGuard";
import ReminderPopover from "./ReminderPopover.vue";
import TaskPlacement from "./TaskPlacement.vue";
import { api, confirmAction } from "../api";
import { completedRange, localMinute } from "../composables/taskTime";
import { type Task } from "../api/types";
import { useTodo } from "../stores/todo";
const props = defineProps<{
  root: Task;
  keyword?: string;
  matches?: Set<string>;
  peers?: Task[];
  compact?: boolean;
  batch?: boolean;
}>();
const emit = defineEmits<{
  edit: [Task | null];
  drag: [Task];
  drop: [Task, DragEvent, "before" | "after" | "inside", string];
}>();
const s = useTodo(),
  expanded = computed({
    get: () =>
      new Set(nodes.value.filter((t) => s.isExpanded(t)).map((t) => t.id)),
    set: (next: Set<string>) => {
      const patch = Object.fromEntries(
        nodes.value
          .filter((t) => expanded.value.has(t.id) !== next.has(t.id))
          .map((t) => [t.id, next.has(t.id)]),
      );
      if (Object.keys(patch).length) void s.saveExpansion(patch);
    },
  }),
  adding = ref<string | null>(null),
  sibling = ref<Task>(),
  placement = ref<Task | null>(null),
  reminding = ref<Task | null>(null),
  tagging = ref<string | null>(null),
  dropHint = ref<string | null>(null),
  draggedId = ref<string | null>(null),
  rowFocus = ref(props.root.id),
  deletePending = ref<string | null>(null);
const impact = ref<Record<string, number>>();
async function splitPaste(t: Task, text: string) {
  if (!(await canLeaveEditor())) return;
  const task = s.taskMap.get(t.id);
  if (task)
    document.dispatchEvent(
      new CustomEvent("todo:split-task", { detail: { task, text } }),
    );
}
function inspectSteps(t: Task) {
  s.activeTask = t.id;
  document.dispatchEvent(new CustomEvent("todo:steps", { detail: t }));
}
let deleteTimer: ReturnType<typeof setTimeout>;
watch(placement, () => {
  if (s.key === "mini") void api("SetEdgeModalBusy", !!placement.value);
});
const nodes = computed(() => s.trees.get(props.root.id) || []),
  index = computed(() => new Map(nodes.value.map((t) => [t.id, t])));
const childMap = computed(() => {
  const map = new Map<string, Task[]>();
  for (const t of nodes.value) {
    if (!t.parentId) continue;
    if (!map.has(t.parentId)) map.set(t.parentId, []);
    map.get(t.parentId)!.push(t);
  }
  for (const list of map.values())
    list.sort((a, b) => {
      if (s.boot?.settings.completedBottom === "true" && a.status !== b.status)
        return a.status === "completed" ? 1 : -1;
      return a.order - b.order || a.id.localeCompare(b.id);
    });
  return map;
});
const children = (id: string) => childMap.value.get(id) || [];
const visibleChildren = (id: string) =>
  children(id).filter(
    (t) =>
      (!s.hideCompleted || t.status !== "completed") &&
      !(
        s.query.filter?.waiting === "active" &&
        t.details?.waitingFor &&
        (!t.details.followUp || t.details.followUp > s.snapshot.today)
      ) &&
      (!props.matches || props.matches.has(t.id)),
  );
const temporaryCollapsed = ref(new Set<string>());
watch(
  () => [props.keyword, s.filterTags],
  () => temporaryCollapsed.value.clear(),
);
const isOpen = (id: string) =>
  props.matches ? !temporaryCollapsed.value.has(id) : expanded.value.has(id);
function titleParts(title: string) {
  const query = props.keyword;
  if (!query) return [title];
  const parts: string[] = [];
  let from = 0;
  const text = title.toLowerCase();
  for (let i = text.indexOf(query); i >= 0; i = text.indexOf(query, from)) {
    parts.push(title.slice(from, i), title.slice(i, i + query.length));
    from = i + query.length;
  }
  parts.push(title.slice(from));
  return parts;
}
function progressHint(t: Task) {
  const p = t.progress!;
  return (
    "已完成 " +
    p.done +
    " / " +
    p.total +
    " 项" +
    (p.hidden ? "，其中 " + p.hidden + " 项不在当天范围内" : "")
  );
}
const rows = computed(() => {
  const out: { task: Task; depth: number }[] = [];
  const walk = (t: Task, depth: number) => {
    out.push({ task: t, depth });
    if (isOpen(t.id)) visibleChildren(t.id).forEach((c) => walk(c, depth + 1));
  };
  walk(props.root, 0);
  return out;
});
const childDraft = ref<{ afterId: string; depth: number } | null>(null);
function draftAnchor(id: string) {
  const parent = rows.value.find((r) => r.task.id === id);
  if (!parent) return null;
  let last = parent.task.id;
  for (const next of rows.value.slice(rows.value.indexOf(parent) + 1)) {
    if (next.depth <= parent.depth) break;
    if (
      s.boot?.settings.completedBottom === "true" &&
      next.depth === parent.depth + 1 &&
      next.task.status === "completed"
    )
      break;
    last = next.task.id;
  }
  return { afterId: last, depth: parent.depth + 1 };
}

function movablePeers(t: Task) {
  return (t.parentId ? children(t.parentId) : props.peers || s.roots).filter(
    (t) => t.status === "pending",
  );
}
function canShift(t: Task, direction: number) {
  if (t.status !== "pending" || s.sortMode !== "manual") return false;
  const peers = movablePeers(t),
    at = peers.findIndex((n) => n.id === t.id);
  return at >= 0 && !!peers[at + direction];
}
async function shift(t: Task, direction: number) {
  if (!(await canLeaveEditor()) || !canShift(t, direction)) return;
  t = s.taskMap.get(t.id) || t;
  const peers = movablePeers(t),
    target = peers[peers.findIndex((n) => n.id === t.id) + direction];
  if (!target) return;
  if (!t.parentId) await s.reorderRoot(t, target, direction > 0);
  else {
    const all = children(t.parentId).filter((n) => n.id !== t.id);
    const beforeId =
      direction < 0
        ? target.id
        : all[all.findIndex((n) => n.id === target.id) + 1]?.id || "";
    await s.run(() =>
      api("Reparent", { ...s.command(t), parentId: t.parentId, beforeId }),
    );
  }
}
function subtreeHeight(id: string): number {
  const visit = (key: string, seen = new Set<string>()): number => {
    if (seen.has(key)) return 5;
    seen.add(key);
    const cs = children(key);
    return 1 + Math.max(0, ...cs.map((c) => visit(c.id, new Set(seen))));
  };
  return visit(id);
}
function toggle(id: string) {
  if (props.matches) {
    if (temporaryCollapsed.value.has(id)) temporaryCollapsed.value.delete(id);
    else temporaryCollapsed.value.add(id);
    return;
  }
  const next = new Set(expanded.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  expanded.value = next;
}
async function titleClick(t: Task) {
  if (props.batch) {
    s.selected = s.selected.includes(t.id)
      ? s.selected.filter((id) => id !== t.id)
      : [...s.selected, t.id];
    return;
  }
  if (s.titleEditing === t.id || !(await canLeaveEditor())) return;
  s.activeTask = t.id;
  s.titleEditing = t.id;
}
async function showPlacement(t: Task) {
  if (!(await canLeaveEditor())) return;
  placement.value = s.taskMap.get(t.id) || t;
}
function resetDelete() {
  clearTimeout(deleteTimer);
  deletePending.value = null;
}
function outside(e: PointerEvent) {
  if (
    !(e.target as HTMLElement).closest(`[data-delete-owner="${props.root.id}"]`)
  )
    resetDelete();
}
async function del(t: Task) {
  if (!(await canLeaveEditor())) return;
  if (deletePending.value !== t.id) {
    resetDelete();
    deletePending.value = t.id;
    impact.value = undefined;
    try {
      const report = await api<Record<string, number>>(
        "DeleteImpact",
        t.rootId,
        t.id,
      );
      if (deletePending.value !== t.id) return;
      impact.value = report;
      deleteTimer = setTimeout(resetDelete, 5000);
    } catch (e) {
      resetDelete();
      s.error = String(e);
    }

    return;
  }
  if (!impact.value) return;
  const latest = s.taskMap.get(t.id);
  if (latest) await s.remove(latest);
  resetDelete();
}
function revealRequested(e: Event) {
  let t = index.value.get((e as CustomEvent).detail);
  if (!t) return;
  const next = new Set(expanded.value);
  let count = 0;
  while (t && count++ < 200) {
    next.add(t.id);
    t = t.parentId ? index.value.get(t.parentId) : undefined;
  }
  expanded.value = next;
}
function addRequested(e: Event) {
  const detail = (e as CustomEvent).detail;
  if (detail.rootId === props.root.id) {
    const t = index.value.get(detail.id);
    if (t) void add(t);
  }
}
async function siblingRequested(e: Event) {
  const t = index.value.get((e as CustomEvent).detail.id);
  if (!t?.parentId) return;
  sibling.value = undefined;
  adding.value = null;
  await nextTick();
  sibling.value = t;
}
const siblingAnchor = computed(() => {
  const at = rows.value.findIndex((r) => r.task.id === sibling.value?.id);
  if (at < 0) return null;
  const depth = rows.value[at].depth;
  let last = rows.value[at].task.id;
  for (const next of rows.value.slice(at + 1)) {
    if (next.depth <= depth) break;
    last = next.task.id;
  }
  return { afterId: last, depth };
});
async function outdentRequested(e: Event) {
  const t = index.value.get((e as CustomEvent).detail.id);
  if (t?.parentId) await indent(t, true);
}
onMounted(() => {
  document.addEventListener("pointerdown", outside);
  document.addEventListener("todo:add-child", addRequested);
  document.addEventListener("todo:reveal-task", revealRequested);
  document.addEventListener("todo:new-sibling", siblingRequested);
  document.addEventListener("todo:outdent-task", outdentRequested);
});
onUnmounted(() => {
  resetDelete();
  document.removeEventListener("pointerdown", outside);
  document.removeEventListener("todo:add-child", addRequested);
  document.removeEventListener("todo:reveal-task", revealRequested);
  document.removeEventListener("todo:new-sibling", siblingRequested);
  document.removeEventListener("todo:outdent-task", outdentRequested);
});
async function add(t: Task) {
  const ancestors = [t.id];
  let current = t;
  while (current.parentId) {
    ancestors.push(current.parentId);
    current = index.value.get(current.parentId)!;
    if (!current) break;
  }
  if (ancestors.length >= 5) {
    s.inform("任务最多支持 5 层（包含根任务）");
    return;
  }
  expanded.value = new Set([...expanded.value, ...ancestors]);
  childDraft.value = draftAnchor(t.id);
  adding.value = t.id;
  sibling.value = undefined;
  await nextTick();
}
async function indent(t: Task, out = false) {
  if (!(await canLeaveEditor())) return;
  t = s.taskMap.get(t.id) || t;
  if (!t.parentId) return;
  let parent: string | undefined,
    before = "";
  if (out) {
    const p = index.value.get(t.parentId);
    if (!p?.parentId) {
      const roots = s.snapshot.tasks
        .filter((n) => !n.parentId && n.status !== "skipped")
        .sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
      const at = roots.findIndex((n) => n.id === t.rootId);
      const moved = await s.run(() =>
        api(
          "Promote",
          { ...s.command(t), beforeId: roots[at + 1]?.id || "" },
          s.snapshot.revision,
        ),
      );
      if (moved) await focusTask(t.id);
      return;
    }
    parent = p.parentId;
    const peers = children(parent),
      i = peers.findIndex((x) => x.id === p.id);
    before = peers[i + 1]?.id || "";
  } else {
    const peers = children(t.parentId),
      i = peers.findIndex((x) => x.id === t.id);
    if (i <= 0) {
      s.inform("前面没有可作为父节点的任务");
      return;
    }
    parent = peers[i - 1].id;
  }
  const moved = await s.run(() =>
    api("Reparent", { ...s.command(t), parentId: parent, beforeId: before }),
  );
  if (parent) expanded.value = new Set([...expanded.value, parent]);
  if (moved) await focusTask(t.id);
}
async function focusTask(id: string) {
  s.activeTask = id;
  await nextTick();
  document.querySelector<HTMLElement>(`[data-node="${id}"]`)?.focus();
}
async function keydown(e: KeyboardEvent, t: Task) {
  if (e.key === "Escape" && deletePending.value) {
    e.preventDefault();
    e.stopPropagation();
    resetDelete();
    return;
  }
  if ((e.target as HTMLElement).matches("input,textarea")) return;
  if (
    (e.target as HTMLElement).matches("button") &&
    ((e.key === "Enter" && !e.shiftKey) || e.key === " ")
  )
    return;
  const mod = e.metaKey || e.ctrlKey;
  if (e.isComposing) return;
  if (e.key === "Enter" && e.shiftKey) {
    e.preventDefault();
    await add(t);
  } else if (e.key === "Enter") {
    e.preventDefault();
    document.dispatchEvent(
      new CustomEvent("todo:new-sibling", {
        detail: { id: t.id, rootId: t.rootId },
      }),
    );
  } else if (
    e.key === "Tab" &&
    e.shiftKey &&
    t.parentId &&
    e.target === e.currentTarget
  ) {
    e.preventDefault();
    e.stopPropagation();
    await indent(t, true);
  } else if (e.key === " ") {
    e.preventDefault();
    await s.complete(t);
  } else if (e.key === "Backspace" || e.key === "Delete") {
    e.preventDefault();
    await del(t);
  } else if (mod && e.key === "]") {
    e.preventDefault();
    await indent(t);
  } else if (mod && e.key === "[") {
    e.preventDefault();
    await indent(t, true);
  } else if (e.key.startsWith("Arrow")) {
    e.preventDefault();
    const i = rows.value.findIndex((r) => r.task.id === t.id);
    if (e.key === "ArrowRight") {
      if (visibleChildren(t.id).length && !isOpen(t.id)) toggle(t.id);
      else rowFocus.value = rows.value[i + 1]?.task.id || t.id;
    } else if (e.key === "ArrowLeft") {
      if (visibleChildren(t.id).length && isOpen(t.id)) toggle(t.id);
      else rowFocus.value = t.parentId || t.id;
    } else {
      const visible = Array.from(
        document.querySelectorAll<HTMLElement>("[data-node]"),
      );
      const position = visible.findIndex((el) => el.dataset.node === t.id);
      const target = visible[position + (e.key === "ArrowDown" ? 1 : -1)];
      if (target) {
        target.focus();
        return;
      }
    }
    await nextTick();
    document
      .querySelector<HTMLElement>(`[data-node="${rowFocus.value}"]`)
      ?.focus();
  }
}
function dragHint(t: Task) {
  if (s.sortMode !== "manual") return "切换到手动排序后可拖动";
  if (props.batch && s.selected.length > 1)
    return s.selected.includes(t.id)
      ? "拖动所选项，或在目标的移动按钮按回车"
      : "按回车将所选任务移入「" + t.title + "」";
  return "拖动调整顺序或层级，按 ↑ ↓ 键同级排序";
}
async function moveByKey(t: Task) {
  if (s.saving || s.sortMode !== "manual") return;
  if (props.batch && s.selected.length > 1) {
    if (s.selected.includes(t.id))
      return s.inform("请选择新父任务的移动按钮，按回车确认");
    if (await canLeaveEditor())
      await s.dropProjected(s.selected[0], {
        parentId: t.id,
        after: true,
        depth: 0,
        siblings: [...s.selected],
      });
    return;
  }
  s.inform("按 ↑ ↓ 键同级排序，按 Tab 退出");
}
async function sortByKey(t: Task, direction: number) {
  if (s.saving || s.sortMode !== "manual") return;
  if (props.batch && s.selected.length > 1)
    return s.inform("请在目标任务的移动按钮按回车");
  if (!canShift(t, direction))
    return s.inform(direction < 0 ? "已是同级首项" : "已是同级末项");
  await shift(t, direction);
  await nextTick();
  document
    .querySelector<HTMLElement>(`[data-node="${t.id}"] .drag-handle`)
    ?.focus();
}
function beginPointerDrag(e: PointerEvent, t: Task) {
  if (!props.batch || s.selected.length < 2) {
    startTaskDrag(e, t.id);
    return;
  }
  if (!s.selected.includes(t.id)) {
    s.inform("请从已选择的任务开始拖动");
    return;
  }
  const error = siblingSelection(s.selected, s.taskMap);
  if (error) {
    s.inform(error);
    return;
  }
  startTaskDrag(e, t.id, [...s.selected]);
}
function startDrag(e: DragEvent, t: Task) {
  if (e.isTrusted) {
    e.preventDefault();
    return;
  }
  if (!e.dataTransfer || s.saving || t.status !== "pending") {
    e.preventDefault();
    return;
  }
  e.dataTransfer.effectAllowed = "move";
  e.dataTransfer.setData("text/plain", t.id);
  const row = (e.target as HTMLElement).closest(".task-row") as HTMLElement;
  const ghost = row.cloneNode(true) as HTMLElement;
  ghost.className = "task-row drag-preview";
  ghost.style.width = Math.min(row.clientWidth, 420) + "px";
  ghost.style.position = "fixed";
  ghost.style.left = "-10000px";
  document.body.appendChild(ghost);
  e.dataTransfer.setDragImage(ghost, 28, 18);
  requestAnimationFrame(() => ghost.remove());
  draggedId.value = t.id;
  emit("drag", t);
}
function dropPosition(e: DragEvent) {
  if (taskDropPlacement(e)) return taskDropPlacement(e)!;
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
  const y = e.clientY - r.top;
  return e.altKey || y < r.height * 0.25
    ? "before"
    : y > r.height * 0.75
      ? "after"
      : "inside";
}
async function dropNode(e: DragEvent, t: Task) {
  e.preventDefault();
  const projected = taskDropProjection(e);
  if (projected) {
    const id = e.dataTransfer?.getData("text/plain") || "";
    if (await canLeaveEditor()) await s.dropProjected(id, projected);
    return;
  }
  const mode = dropPosition(e);
  const sourceID = e.dataTransfer?.getData("text/plain") || "";
  if (!(await canLeaveEditor())) return;
  dropHint.value = null;
  const source = s.taskMap.get(sourceID);
  if (!source || source.id === t.id || source.status !== "pending") return;
  if (mode !== "inside" && !source.parentId && !t.parentId) {
    emit("drop", t, e, mode, source.id);
    return;
  }
  if (mode !== "inside" && source.parentId && source.rootId === t.rootId) {
    const parent = t.parentId || t.rootId;
    const peers = children(parent).filter((node) => node.id !== source.id);
    const beforeId = t.parentId
      ? mode === "before"
        ? t.id
        : peers[peers.findIndex((node) => node.id === t.id) + 1]?.id || ""
      : mode === "before"
        ? peers[0]?.id || ""
        : "";
    await s.run(() =>
      api("Reparent", {
        ...s.command(source),
        parentId: t.parentId || t.rootId,
        beforeId,
      }),
    );
    return;
  }
  if (
    !source.parentId &&
    (source.remindAt || source.description) &&
    !(await confirmAction(
      "作为子任务后将继承目标任务的日期与提醒。原描述会追加到目标根任务的描述；每天的任务仅移动当前实例。继续？",
    ))
  )
    return;
  const parentId = mode !== "inside" && t.parentId ? t.parentId : t.id;
  const peers = children(parentId).filter((node) => node.id !== source.id);
  const beforeId =
    mode !== "inside" && t.parentId
      ? mode === "before"
        ? t.id
        : peers[peers.findIndex((node) => node.id === t.id) + 1]?.id || ""
      : "";
  const result = await s.run(() =>
    api(
      "Nest",
      { ...s.command(source), parentId, beforeId },
      s.snapshot.revision,
    ),
  );
  if (result) expanded.value = new Set([...expanded.value, parentId]);
}
</script>
<template>
  <section class="task-tree" :class="{ compact }" :aria-label="root.title">
    <TransitionGroup
      tag="div"
      role="list"
      :aria-label="root.title"
      :css="false"
      @enter="(el, done) => reveal(el, 'row', done)"
      @leave="(el, done) => leave(el, 'row', done)"
      @enter-cancelled="cancelMotion"
      @leave-cancelled="cancelMotion"
      move-class="task-move"
    >
      <div v-for="{ task: t, depth } in rows" :key="t.id" role="listitem">
        <div
          class="task-row group"
          :class="{
            done: t.status === 'completed',
            root: !t.parentId,
            'is-dragging': draggedId === t.id,
            'drop-target': dropHint === t.id,
            selected: batch ? s.selected.includes(t.id) : s.activeTask === t.id,
          }"
          :style="{ '--depth': Math.min(depth, 5) }"
          role="group"
          :aria-label="`${t.title}，第 ${depth + 1} 级任务`"
          :tabindex="rowFocus === t.id ? 0 : -1"
          :data-node="t.id"
          :data-parent="t.parentId || undefined"
          :data-status="t.status"
          :data-height="subtreeHeight(t.id)"
          @dragenter.prevent="dropHint = t.id"
          @dragleave="
            if (
              !($event.currentTarget as HTMLElement).contains(
                $event.relatedTarget as Node,
              )
            )
              dropHint = null;
          "
          @dragend="
            draggedId = null;
            dropHint = null;
          "
          @drop="dropHint = null"
          @keydown="keydown($event, t)"
          @focus="
            rowFocus = t.id;
            s.activeTask = t.id;
          "
          @click="
            ($event.target as HTMLElement).closest(
              'button,input,textarea,.drag-handle',
            ) || titleClick(t)
          "
          @dragover.prevent="dropHint = t.id"
          @drop.stop="dropNode($event, t)"
        >
          <input
            v-if="batch"
            type="checkbox"
            class="task-select"
            :class="{ 'root-select': !t.parentId }"
            :aria-label="'选择 ' + t.title"
            :checked="s.selected.includes(t.id)"
            @change="
              s.selected = s.selected.includes(t.id)
                ? s.selected.filter((id) => id !== t.id)
                : [...s.selected, t.id]
            "
          />
          <span v-if="depth && !batch" aria-hidden="true" class="tree-branch" />
          <button
            type="button"
            class="drag-handle"
            :aria-label="'移动任务 ' + t.title"
            :disabled="
              t.status !== 'pending' || s.saving || s.sortMode !== 'manual'
            "
            @keydown.up.prevent.stop="sortByKey(t, -1)"
            @keydown.down.prevent.stop="sortByKey(t, 1)"
            @click.stop="$event.detail === 0 && moveByKey(t)"
            :draggable="false"
            :data-drag-enabled="
              !s.saving && s.sortMode === 'manual' && t.status === 'pending'
            "
            @dragstart="startDrag($event, t)"
            @pointerdown="
              !s.saving &&
              t.status === 'pending' &&
              s.sortMode === 'manual' &&
              beginPointerDrag($event, t)
            "
            :data-tip="dragHint(t)"
          >
            <GripVertical :size="13" />
          </button>
          <button
            v-if="visibleChildren(t.id).length"
            class="tree-toggle"
            :aria-label="isOpen(t.id) ? '折叠子任务' : '展开子任务'"
            :aria-expanded="isOpen(t.id)"
            @click="toggle(t.id)"
          >
            <ChevronRight
              :size="13"
              :class="{ rotate: isOpen(t.id) }"
            /></button
          ><span v-else class="tree-toggle spacer" />
          <button
            v-complete="t.status === 'completed'"
            class="task-check"
            :class="{
              checked: t.status === 'completed',
              partial: t.status !== 'completed' && !!t.progress?.done,
            }"
            :aria-label="
              t.status === 'completed' ? '取消完成' : '完成任务及所有后代'
            "
            :disabled="s.saving"
            :aria-pressed="t.status === 'completed'"
            @click="s.complete(t)"
          >
            <svg v-if="t.status === 'completed'" viewBox="0 0 16 16">
              <path d="m3 8 3 3 7-7" /></svg
            ><span v-else-if="!!t.progress?.done" />
          </button>
          <div class="task-copy">
            <InlineTitle
              v-if="s.titleEditing === t.id"
              :task="t"
              @paste="splitPaste(t, $event)"
              @done="s.titleEditing = ''"
            />
            <button
              v-else
              class="task-title"
              :title="t.title"
              :aria-label="t.title"
              @click="titleClick(t)"
              :disabled="s.saving"
            >
              <template v-for="(part, i) in titleParts(t.title)" :key="i"
                ><mark v-if="i % 2">{{ part }}</mark
                ><template v-else>{{ part }}</template></template
              >
            </button>
            <div class="task-metadata">
              <small
                v-if="
                  t.description ||
                  t.details?.description ||
                  t.details?.estimate ||
                  t.details?.waitingFor ||
                  t.details?.sourceUrl ||
                  t.details?.files
                "
                class="context-strip"
              >
                <button
                  v-if="t.description || t.details?.description"
                  class="context-open"
                  aria-label="查看任务描述"
                  @click.stop="emit('edit', t)"
                >
                  <FileText :size="11" />
                </button>
                <button
                  v-if="t.details?.files"
                  class="context-open"
                  :aria-label="'查看 ' + t.details.files + ' 个附件'"
                  @click.stop="emit('edit', t)"
                >
                  <Paperclip :size="11" />{{ t.details.files }}
                </button>
                <button
                  v-if="t.details?.sourceUrl"
                  class="context-open"
                  aria-label="查看来源链接"
                  @click.stop="emit('edit', t)"
                >
                  <Link2 :size="11" />
                </button>
                <span v-if="t.details?.estimate"
                  ><Clock3 :size="11" />{{ t.details.estimate }} 分钟</span
                >
                <span v-if="t.details?.waitingFor"
                  ><Hourglass :size="11" />{{
                    t.details.followUp && t.details.followUp <= s.snapshot.today
                      ? "需跟进"
                      : "等待"
                  }}
                  {{ t.details.waitingFor }} {{ t.details.followUp }}</span
                >
              </small>
              <small
                v-if="deletePending === t.id"
                role="status"
                class="delete-impact"
              >
                <template v-if="impact"
                  >将删除本项及 {{ impact.children }} 个子任务，其中
                  {{ impact.done }} 项已完成 · {{ impact.reminders }} 个提醒 ·
                  {{ impact.files }} 个附件</template
                >
                <template v-else>正在核对删除范围…</template>
              </small>
              <small v-if="t.alarm?.fireAt || t.remindAt" class="task-reminder"
                ><Bell :size="10" />{{
                  new Date(t.alarm?.fireAt || t.remindAt!).toLocaleString(
                    "zh-CN",
                    {
                      month: "2-digit",
                      day: "2-digit",
                      hour: "2-digit",
                      minute: "2-digit",
                    },
                  )
                }}</small
              >
              <small
                v-if="t.status === 'completed' && t.completedAt"
                class="task-time"
                :title="
                  new Date(t.createdAt).toLocaleString() +
                  ' ~ ' +
                  new Date(t.completedAt).toLocaleString()
                "
                >{{ completedRange(t) }}</small
              >
              <small
                v-else-if="t.extendedUntil && !t.followParent"
                class="task-extension"
                :title="
                  '原计划至 ' +
                  localMinute(t.plannedEnd || t.extendedUntil).replace('T', ' ')
                "
              >
                <CalendarDays :size="11" />已延期至
                {{
                  localMinute(t.extendedUntil).slice(5, 10).replace("-", "/")
                }}
              </small>
            </div>
            <div
              v-if="
                t.tagIds?.length &&
                (s.boot?.settings.showTags === 'true' ||
                  s.activeTask === t.id ||
                  tagging === t.id ||
                  (batch && s.selected.includes(t.id)))
              "
              class="task-tags"
            >
              <small
                v-for="tag in s.tags.filter((x) => t.tagIds.includes(x.id))"
                :key="tag.id"
                class="tag-chip"
                :style="tagStyle(tag)"
                >{{ tag.name }}</small
              >
            </div>
          </div>
          <TagPopover
            v-if="tagging === t.id"
            :task="t"
            @close="tagging = null"
          />
          <button
            v-if="t.progress"
            @click.stop="inspectSteps(t)"
            class="task-progress"
            :title="progressHint(t) + '，查看全部步骤'"
            :aria-label="progressHint(t)"
          >
            <span class="progress-count"
              >{{ t.progress.done }}/{{ t.progress.total }}</span
            >
            <span class="progress-track" aria-hidden="true"
              ><span
                :style="{
                  transform:
                    'scaleX(' + t.progress.done / t.progress.total + ')',
                }"
            /></span>
            <span
              v-if="t.progress.hidden"
              class="progress-hidden"
              aria-hidden="true"
              >{{ t.progress.hidden }} 项跨日</span
            >
          </button>
          <div
            class="task-actions"
            :class="{ 'confirming-delete': deletePending === t.id }"
          >
            <button
              class="icon-button action-tag"
              :aria-label="'设置标签 ' + t.title"
              :data-tag-trigger="t.id"
              title="标签"
              @click.stop="
                s.activeTask = t.id;
                tagging = tagging === t.id ? null : t.id;
              "
            >
              <TagIcon :size="13" />
            </button>
            <button
              v-if="canShift(t, -1)"
              class="icon-button action-order"
              aria-label="上移任务"
              title="上移任务"
              :disabled="s.saving"
              @click.stop="shift(t, -1)"
            >
              <ArrowUp :size="14" />
            </button>
            <button
              v-if="canShift(t, 1)"
              class="icon-button action-order"
              aria-label="下移任务"
              title="下移任务"
              :disabled="s.saving"
              @click.stop="shift(t, 1)"
            >
              <ArrowDown :size="14" />
            </button>
            <button
              v-if="!t.parentId || !t.followParent"
              class="icon-button reminder-trigger action-reminder"
              :data-reminder-trigger="t.id"
              aria-label="设置提醒"
              title="设置提醒"
              @click.stop="reminding = reminding?.id === t.id ? null : t"
            >
              <Bell :size="14" />
            </button>
            <button
              class="icon-button task-settings-trigger action-edit"
              aria-label="任务设置"
              title="任务设置"
              @click.stop="emit('edit', t)"
            >
              <Pencil :size="14" />
            </button>
            <button
              class="icon-button action-date"
              :aria-label="t.parentId ? '调整时间或父任务' : '调整任务时间'"
              :title="t.parentId ? '调整时间或父任务' : '调整任务时间'"
              @click.stop="showPlacement(t)"
            >
              <CalendarDays :size="14" />
            </button>
            <button
              class="icon-button action-delete"
              :class="{ armed: deletePending === t.id }"
              :data-delete-owner="root.id"
              :aria-label="deletePending === t.id ? '确认删除任务' : '删除任务'"
              :title="
                deletePending === t.id
                  ? '再次点击确认删除整个分支；Esc 取消'
                  : '删除任务及其子任务'
              "
              :disabled="s.saving"
              @click.stop="del(t)"
            >
              <Check v-if="deletePending === t.id" :size="15" /><Trash2
                v-else
                :size="14"
              />
            </button>
          </div>
        </div>
        <div
          v-if="sibling && siblingAnchor?.afterId === t.id"
          class="draft-task-row sibling-task-row"
          :style="{ paddingLeft: `${siblingAnchor.depth * 18 + 31}px` }"
        >
          <span class="draft-check" /><InlineTitle
            :key="sibling.id"
            :after-task="sibling"
            @done="sibling = undefined"
          />
        </div>
        <div
          v-if="adding && childDraft?.afterId === t.id"
          class="draft-task-row sibling-task-row"
          :style="{ paddingLeft: `${childDraft.depth * 18 + 31}px` }"
        >
          <span class="draft-check" /><InlineTitle
            :key="adding!"
            :parent-task="index.get(adding!)"
            @done="adding = null"
          />
        </div>
      </div>
    </TransitionGroup>
  </section>
  <ReminderPopover
    v-if="reminding"
    :task="s.taskMap.get(reminding.id) || reminding"
    @close="reminding = null"
  />
  <TaskPlacement v-if="placement" :task="placement" @close="placement = null" />
</template>

<style scoped>
.task-metadata {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 1px 8px;
  min-width: 0;
}
.task-metadata:empty {
  display: none;
}
.task-metadata .delete-impact {
  flex-basis: 100%;
}
.context-strip,
.context-strip span,
.context-open {
  display: flex;
  align-items: center;
  gap: 3px;
  font-size: 11px;
  line-height: 16px;
  color: var(--muted);
  min-width: 0;
  overflow-wrap: anywhere;
}
.context-strip {
  gap: 7px;
  flex-wrap: wrap;
}
.context-open {
  min-height: 16px;
  min-width: 14px;
  justify-content: center;
  border-radius: 3px;
}
.context-open:is(:hover, :focus-visible) {
  background: var(--secondary);
  color: var(--text);
}
.context-strip svg {
  flex-shrink: 0;
}
</style>
