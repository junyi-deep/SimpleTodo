<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, nextTick, watch } from "vue";
import {
  Search,
  X,
  ArrowUpRight,
  Undo2,
  RotateCcw,
  Trash2,
  Layers,
  Inbox,
  CornerDownLeft,
  ChevronRight,
  Check,
} from "lucide-vue-next";
import { api, previewMode, confirmAction } from "../api";
import { useTodo } from "../stores/todo";
import { type Task, type Snapshot, dayString } from "../api/types";
import CustomSelect from "./CustomSelect.vue";
import { restoreDialogFocus } from "../composables/dialogFocus";
type Hit = {
  id: string;
  rootId: string;
  kind: string;
  title: string;
  context: string;
  snippet: string;
  day: string;
};
type ChangeList = {
  op: string;
  revision: string;
  undoable: boolean;
  items: {
    id: string;
    title: string;
    count: number;
    parent: string;
    parentTitle: string;
    removed: number;
  }[];
};
type Template = { id: string; title: string };
const props = defineProps<{
  mode: string;
  task?: Task;
  query?: string;
  position?: number;
  limit?: number;
}>();
const emit = defineEmits<{
  close: [];
  jump: [string, string, number, number];
  action: [string];
}>();
const s = useTodo(),
  dialog = ref<HTMLDialogElement>(),
  content = ref<HTMLElement>(),
  input = ref<HTMLInputElement>();
const query = ref(props.query || ""),
  error = ref(""),
  busy = ref(false),
  hits = ref<Hit[]>([]),
  more = ref(false),
  changes = ref<ChangeList>(),
  parents = ref<Record<string, string>>({}),
  templates = ref<Template[]>([]),
  name = ref(""),
  day = ref(s.date),
  tree = ref<Task[]>([]),
  queue = ref<Task[]>([]),
  active = ref(0),
  restoring = ref(""),
  scheduled = ref(s.boot?.today || s.date);
const headings: Record<string, string> = {
  followups: "到期跟进",
  search: "全局搜索",
  commands: "命令面板",
  trash: "最近删除",
  tree: "任务模板",
  steps: "全部步骤",
  triage: "整理收集箱",
};
const commands = computed(() =>
  [
    ["new", "快速记录", "⌘ / Ctrl N"],
    ["search", "全局搜索", "⌘ / Ctrl ⇧ P"],
    ["today", "回到今天", "⌘ / Ctrl T"],
    ...(props.task
      ? [
          ["edit", "编辑选中任务", ""],
          ...(!props.task.parentId && props.task.status === "pending"
            ? [["tomorrow", "改到明天", ""]]
            : []),
          ["focus", "专注选中任务", "⌘ / Ctrl ⇧ F"],
          ["tree", "存为任务模板", ""],
        ]
      : [["tree", "任务模板", ""]]),
    ["triage", "整理收集箱", ""],
    ["trash", "最近删除", ""],
    ["undo", "撤销上次任务操作", "⌘ / Ctrl Z"],
    ["calendar", "打开日历", ""],
    ["review", "打开复盘", ""],
    ["settings", "打开设置", ""],
  ].filter((x) =>
    x.join(" ").toLowerCase().includes(query.value.trim().toLowerCase()),
  ),
);
const grouped = computed(() =>
  ["任务", "子任务", "笔记"]
    .map((kind) => ({ kind, rows: hits.value.filter((h) => h.kind === kind) }))
    .filter((x) => x.rows.length),
);
const current = computed(() => queue.value[0]);
const originalDay = computed(
  () =>
    s.taskMap.get(props.task?.rootId || "")?.date ||
    tree.value[0]?.date ||
    s.date,
);
const daysOld = (t: Task) =>
  Math.max(0, Math.floor((Date.now() - t.createdAt) / 86400000));
function info(t: Task) {
  const state = t.status === "completed" ? "已完成 · " : "";
  if (t.followParent) return state + "跟随父任务";
  if (!t.parentId) return t.date || "未排期";
  const start = dayString(new Date(t.startAt)),
    end = t.endAt ? dayString(new Date(t.endAt)) : "";
  return (
    state +
    (start > originalDay.value
      ? "尚未开始 · "
      : end && end < originalDay.value
        ? "已过期 · "
        : "") +
    start +
    " 至 " +
    (end || "持续")
  );
}
let seq = 0,
  timer: ReturnType<typeof setTimeout>;
async function refresh(append = false) {
  const run = ++seq;
  busy.value = true;
  error.value = "";
  try {
    if (props.mode === "search") {
      const list = await api<Hit[]>(
        "GlobalSearch",
        query.value,
        append ? hits.value.length : 0,
      );
      if (run !== seq) return;
      more.value = list.length > 50;
      hits.value = [...(append ? hits.value : []), ...list.slice(0, 50)];
    } else if (props.mode === "trash") {
      const result = await api<ChangeList>("TaskChanges", query.value);
      if (run === seq) changes.value = result;
    } else if (props.mode === "tree") {
      templates.value = await api("Collections", "tree");
    } else if (props.mode === "steps" && props.task) {
      const all = await api<Task[]>("ReadTree", props.task.rootId);
      const ids = new Set([props.task.id]);
      const children = new Map<string, string[]>();
      for (const n of all)
        if (n.parentId)
          children.set(n.parentId, [...(children.get(n.parentId) || []), n.id]);
      ids.forEach((id) => {
        for (const child of children.get(id) || []) ids.add(child);
      });
      tree.value = all.filter((t) => {
        if (t.parentId && ids.has(t.parentId)) ids.add(t.id);
        return ids.has(t.id);
      });
    } else if (props.mode === "triage") {
      const snap = await api<Snapshot>("Query", {
        view: "inbox",
        limit: 10000,
        filter: { hideCompleted: true },
      });
      queue.value = snap.tasks
        .filter((t) => !t.parentId)
        .sort((a, b) => a.createdAt - b.createdAt);
    }
  } catch (e) {
    error.value = String(e);
  } finally {
    if (seq === run) busy.value = false;
  }
}
watch(query, () => {
  active.value = 0;
  clearTimeout(timer);
  timer = setTimeout(() => void refresh(), 130);
});
restoreDialogFocus(props.task?.id);
onMounted(async () => {
  dialog.value?.showModal();
  input.value?.focus();
  await refresh();
  while (more.value && hits.value.length < (props.limit || 0) && !error.value)
    await refresh(true);
  await nextTick();
  if (content.value) content.value.scrollTop = props.position || 0;
});
onUnmounted(() => {
  clearTimeout(timer);
  seq++;
});
async function gotoStep(t: Task) {
  if (!t.parentId || !t.logicalId) {
    jump(t.id);
    return;
  }
  let target = originalDay.value;
  let cursor: Task | undefined = t;
  while (cursor?.parentId) {
    if (!cursor.followParent) {
      const first = dayString(new Date(cursor.startAt)),
        last = cursor.endAt ? dayString(new Date(cursor.endAt)) : "";
      if (target < first) target = first;
      if (last && target > last) target = last;
    }
    const pid: string = cursor.parentId;
    cursor = tree.value.find((x) => x.id === pid);
  }
  if (target === originalDay.value) {
    jump(t.id);
    return;
  }
  try {
    const days = await api<Snapshot>("Query", {
      view: "day",
      date: target,
      limit: 10000,
    });
    const step = days.tasks.find((x) => x.logicalId === t.logicalId);
    if (!step) {
      error.value = "该步骤在 " + target + " 没有排期，可在原任务详情调整时间";
      return;
    }
    jump(step.id);
  } catch (e) {
    error.value = String(e);
  }
}
function jump(id: string) {
  emit(
    "jump",
    id,
    query.value,
    content.value?.scrollTop || 0,
    hits.value.length,
  );
}
async function choose(hit: Hit) {
  if (hit.kind !== "笔记") {
    jump(hit.id);
    return;
  }
  if (s.key === "review") {
    window.dispatchEvent(new CustomEvent("review:note", { detail: hit.id }));
    emit("close");
    return;
  }
  if (previewMode)
    window.open(
      "/?preview=1&window=review&noteId=" + encodeURIComponent(hit.id),
      "_blank",
      "noopener",
    );
  else await api("OpenReviewNote", hit.id);
}
async function action(method: string, ...args: any[]) {
  if (busy.value) return;
  busy.value = true;
  try {
    const id = await api<string>(method, ...args);
    await s.load();
    if (method === "UseTemplate") {
      jump(id);
      return;
    }
    if (method === "UndoChange") {
      s.inform("已撤销");
      emit("close");
      return;
    }
    name.value = "";
    await refresh();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function purge(id: string, title: string) {
  if (
    await confirmAction(
      "永久删除「" +
        title +
        "」和它的子任务？仅被此分支使用的附件也会清除，此操作无法撤销。",
    )
  )
    await action("PurgeBranch", id);
}
async function triage(type: string) {
  const t = current.value;
  if (busy.value || !t) return;
  busy.value = true;
  error.value = "";
  try {
    if (type === "delete") {
      if (!(await confirmAction("移到最近删除？整棵任务树可恢复。"))) return;
      await api("Delete", s.command(t));
    } else if (type !== "keep")
      await api("Move", {
        ...s.command(t),
        date: type === "today" ? s.boot?.today : scheduled.value,
      });
    queue.value.shift();
    await s.load();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
function key(e: KeyboardEvent) {
  if (e.isComposing) return;
  if (props.mode === "triage" && !(e.target instanceof HTMLInputElement)) {
    const map: Record<string, string> = {
      t: "today",
      k: "keep",
      d: "date",
      Delete: "delete",
    };
    if (map[e.key]) {
      e.preventDefault();
      void triage(map[e.key]);
    }
  }
  if (
    !["search", "commands"].includes(props.mode) ||
    !(e.target instanceof HTMLInputElement)
  )
    return;
  const options = Array.from(
    content.value?.querySelectorAll<HTMLButtonElement>(".finder-result") || [],
  );
  if (!options.length) return;
  if (e.key === "Enter") {
    e.preventDefault();
    options[active.value]?.click();
  }
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    active.value =
      (active.value + (e.key === "ArrowDown" ? 1 : -1) + options.length) %
      options.length;
    options.forEach((el, i) =>
      el.classList.toggle("key-active", i === active.value),
    );
    options[active.value].scrollIntoView({ block: "nearest" });
  }
}
</script>
<template>
  <dialog
    ref="dialog"
    class="task-finder"
    v-motion
    :aria-label="headings[mode]"
    @keydown.stop="key"
    @cancel.prevent="emit('close')"
    @click.self="emit('close')"
  >
    <header class="dialog-header">
      <strong>{{ headings[mode] }}</strong
      ><button
        class="icon-button"
        :aria-label="'关闭' + headings[mode]"
        @click="emit('close')"
      >
        <X :size="15" />
      </button>
    </header>
    <label
      v-if="['search', 'commands', 'trash'].includes(mode)"
      class="finder-input"
    >
      <Search :size="15" /><input
        ref="input"
        v-model="query"
        :placeholder="
          mode === 'commands'
            ? '搜索操作…'
            : mode === 'trash'
              ? '按任务标题查找…'
              : '搜索所有日期的任务、子任务和笔记…'
        "
        :aria-label="headings[mode] + '关键词'"
    /></label>
    <div class="finder-body" ref="content">
      <template v-if="mode === 'commands'">
        <button
          v-for="cmd in commands"
          :key="cmd[0]"
          class="finder-result"
          @click="emit('action', cmd[0])"
        >
          <span>{{ cmd[1] }}</span
          ><kbd>{{ cmd[2] }}</kbd>
        </button>
        <p v-if="!commands.length">没有匹配的操作</p>
      </template>
      <template v-if="mode === 'search'">
        <section v-for="g in grouped" :key="g.kind">
          <h4>{{ g.kind }}</h4>
          <button
            v-for="h in g.rows"
            :key="h.id"
            class="finder-result"
            @click="choose(h)"
          >
            <span
              ><strong>{{ h.title }}</strong
              ><small>{{
                [h.day || "未排期", h.context, h.snippet]
                  .filter(Boolean)
                  .join(" · ")
              }}</small></span
            ><ArrowUpRight :size="14" />
          </button>
        </section>
        <p v-if="!hits.length && !busy">
          {{
            query
              ? "没有找到相关内容"
              : "输入任务、标签或笔记关键词，支持拼音首字母。"
          }}
        </p>
        <button class="text-button" v-if="more" @click="refresh(true)">
          加载更多
        </button>
      </template>
      <template v-if="mode === 'trash' && changes">
        <button
          class="finder-result"
          v-if="changes.undoable"
          @click="action('UndoChange', changes.revision)"
        >
          <Undo2 :size="14" /><span>撤销{{ changes.op }}</span>
        </button>
        <div v-for="t in changes.items" :key="t.id" class="trash-item">
          <div class="finder-result">
            <span
              ><strong>{{ t.title }}</strong
              ><small
                >{{ new Date(t.removed).toLocaleString() }} · {{ t.count }} 项 ·
                {{
                  t.parentTitle || (t.parent ? "原父任务已删除" : "主任务")
                }}</small
              ></span
            >
            <button
              class="icon-button"
              :aria-label="'恢复 ' + t.title"
              @click="
                t.parent && !t.parentTitle
                  ? (restoring = t.id)
                  : action('RestoreBranch', t.id, '')
              "
            >
              <RotateCcw :size="15" />
            </button>
            <button
              class="icon-button purge"
              :aria-label="'永久删除 ' + t.title"
              @click="purge(t.id, t.title)"
            >
              <Trash2 :size="15" />
            </button>
          </div>
          <div v-if="restoring === t.id" class="inline-actions">
            <CustomSelect
              :model-value="parents[t.id] || '-'"
              @update:model-value="parents[t.id] = String($event)"
              aria-label="恢复到"
              searchable
            >
              <option value="-">恢复为独立主任务</option>
              <option
                v-for="n in s.snapshot.tasks.filter(
                  (x) => x.status === 'pending',
                )"
                :key="n.id"
                :value="n.id"
              >
                {{ n.title }}
              </option> </CustomSelect
            ><button
              class="button"
              @click="action('RestoreBranch', t.id, parents[t.id] || '-')"
            >
              确认恢复
            </button>
          </div>
        </div>
        <p v-if="!changes.items.length">没有符合条件的删除记录</p>
      </template>
      <template v-if="mode === 'followups'">
        <button
          v-for="h in s.snapshot.followUps"
          :key="h.id"
          class="finder-result"
          @click="jump(h.id)"
        >
          <span
            ><strong>{{ h.title }}</strong
            ><small>{{
              [h.day, h.context, h.snippet].filter(Boolean).join(" · ")
            }}</small></span
          ><ArrowUpRight :size="14" />
        </button>
        <p v-if="!s.snapshot.followUps?.length">暂无到期的跟进任务</p></template
      >
      <template v-if="mode === 'tree'">
        <label class="field"
          ><span>模板使用日期</span><input type="date" v-model="day"
        /></label>
        <div class="inline-actions" v-if="task">
          <input
            v-model="name"
            placeholder="保存当前任务树为模板"
            maxlength="80"
            aria-label="模板名称"
          /><button
            class="button"
            :disabled="!name.trim()"
            @click="
              action('SaveCollection', {
                kind: 'tree',
                title: name,
                data: task.rootId,
              })
            "
          >
            保存
          </button>
        </div>
        <p>保留结构、备注、标签和相对排期，重置完成与提醒，不复制附件。</p>
        <div v-for="t in templates" :key="t.id" class="template-line">
          <button
            class="finder-result"
            @click="action('UseTemplate', t.id, day)"
          >
            <Layers :size="14" /><span>{{ t.title }}</span
            ><CornerDownLeft :size="13" /></button
          ><button
            class="icon-button"
            :aria-label="'移除模板 ' + t.title"
            @click="action('RemoveCollection', t.id)"
          >
            <Trash2 :size="14" />
          </button>
        </div>
      </template>
      <template v-if="mode === 'steps'">
        <button
          class="finder-result"
          v-for="n in tree"
          :key="n.id"
          @click="gotoStep(n)"
        >
          <Check v-if="n.status === 'completed'" :size="14" /><ChevronRight
            v-else
            :size="14"
          /><span
            >{{ n.title }}<small>{{ info(n) }}</small></span
          >
        </button>
      </template>
      <template v-if="mode === 'triage'">
        <template v-if="current">
          <h4><Inbox :size="14" />待整理 · {{ queue.length }} 项</h4>
          <strong class="idea">{{ current.title }}</strong>
          <p :class="{ aged: daysOld(current) >= 7 }">
            {{ daysOld(current) }} 天前加入 · {{ current.description }}
          </p>
          <div class="inline-actions">
            <button class="button primary" @click="triage('today')">
              今天 T</button
            ><button class="button" @click="triage('keep')">暂留 K</button>
            <button
              class="icon-button"
              aria-label="移入最近删除"
              @click="triage('delete')"
            >
              <Trash2 :size="15" />
            </button>
          </div>
          <div class="inline-actions">
            <input
              v-model="scheduled"
              type="date"
              aria-label="整理到日期"
            /><button
              class="button"
              :disabled="!scheduled"
              @click="triage('date')"
            >
              安排 D
            </button>
          </div>
        </template>
        <p v-else-if="!busy">本轮整理完毕，暂留的任务仍在收集箱。</p>
      </template>
      <p v-if="error" role="alert" class="error">{{ error }}</p>
    </div>
  </dialog>
</template>
<style scoped>
.task-finder {
  width: min(490px, calc(100vw - 26px));
  max-height: 82vh;
  overflow: hidden;
  padding: 0;
  color: var(--text);
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 12px;
  box-shadow: var(--shadow-dialog);
}
.task-finder[open] {
  display: flex;
  flex-direction: column;
}
.finder-input,
.template-line,
.finder-result,
.finder-body h4 {
  display: flex;
  gap: 8px;
  align-items: center;
}
.finder-input {
  padding: 10px 15px;
  border-bottom: 1px solid var(--border-subtle);
  color: var(--muted);
}
.finder-input input {
  background: transparent;
  min-width: 0;
  flex: 1;
  color: var(--text);
  padding: 0;
  font-size: 13px;
  border: 0;
}
.finder-body {
  overflow: auto;
  padding: 6px 8px 10px;
  min-height: 80px;
  overscroll-behavior: contain;
}
.finder-body h4,
.finder-body p {
  font-size: 11px;
  color: var(--muted);
  font-weight: 500;
  margin: 9px;
}
.finder-body .aged {
  color: var(--action-reminder);
}
.finder-result {
  font-size: 13px;
  padding: 7px 9px;
  border-radius: 6px;
  width: 100%;
  text-align: left;
  min-width: 0;
}
.finder-result span {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.finder-result small,
.finder-result kbd {
  display: block;
  font-size: 11px;
  color: var(--muted);
  white-space: nowrap;
  text-overflow: ellipsis;
  overflow: hidden;
}
.purge:is(:hover, :focus-visible) svg {
  color: var(--danger);
}
.finder-result strong {
  font-weight: 500;
}
.finder-result svg {
  flex-shrink: 0;
  color: var(--muted);
}
button.finder-result:is(:hover, :focus-visible, .key-active),
.trash-item:hover {
  background: var(--secondary);
}
.finder-body .inline-actions {
  display: flex;
  margin: 8px;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
}
.finder-body .inline-actions input {
  flex: 1;
  min-width: 0;
}
.idea {
  display: block;
  margin: 8px;
  font-size: 15px;
  overflow-wrap: anywhere;
}
</style>
