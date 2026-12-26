<script setup lang="ts">
import {
  computed,
  nextTick,
  onMounted,
  onUnmounted,
  reactive,
  ref,
  shallowRef,
  watch,
} from "vue";
import {
  ArrowLeft,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  FilePenLine,
  House,
  NotebookPen,
  Link2,
  PanelRightClose,
  PanelRightOpen,
  X,
} from "lucide-vue-next";
import { api, listen, previewMode } from "../api";
import { dayString, type Note, type Task } from "../api/types";
import { useTodo } from "../stores/todo";
import { tagStyle } from "../composables/tags";
import TaskEditor from "./TaskEditor.vue";
import ReviewFilters from "./review/ReviewFilters.vue";
import ReviewDashboard from "./review/ReviewDashboard.vue";
import NoteLibrary from "./review/NoteLibrary.vue";
import {
  duration,
  indicatorNames,
  preset,
  type Period,
  type ReviewQuery,
  type ReviewResult,
  type NoteLink,
} from "./review/review";
import "./review/review.css";
const s = useTodo(),
  today = computed(() => s.boot?.today || dayString(new Date()));
const q = reactive<ReviewQuery>({
  period: "本年",
  from: today.value.slice(0, 4) + "-01-01",
  until: "",
  basis: "planned",
  daily: false,
  children: false,
  search: "",
  tags: [],
  status: "all",
  drill: "",
  value: "",
  offset: 0,
  rows: false,
});
const report = shallowRef<ReviewResult>(),
  loading = ref(false),
  error = ref(""),
  editor = ref<Task | null>(null);
const noteWidth = ref(33),
  split = ref<HTMLElement>(),
  notes = ref<InstanceType<typeof NoteLibrary>>(),
  hideNotes = ref(false),
  wideNotes = ref(false),
  main = ref<HTMLElement>();
const drillLabel = computed(() =>
  q.drill === "tag"
    ? s.tags.find((t) => t.id === q.value)?.name
    : q.drill === "day"
      ? q.value + " 完成"
      : indicatorNames[q.value],
);
const invalid = computed(() => q.from > (q.until || today.value));
const summaryTitle = computed(() => (q.period || "") + "复盘");
watch(
  () => s.boot?.settings.reviewNoteWidth,
  (v) => {
    if (v) noteWidth.value = Math.max(25, Math.min(50, Number(v)));
  },
  { immediate: true },
);
let rev = 0,
  timer = 0,
  homeScroll = 0;
async function load() {
  window.clearTimeout(timer);
  const seq = ++rev;
  if (invalid.value) {
    loading.value = false;
    return;
  }
  loading.value = true;
  try {
    const result = await api<ReviewResult>("ReviewReport", { ...q });
    if (seq !== rev) return;
    error.value = "";
    report.value = result;
    if (q.offset && q.offset >= result.matches) {
      q.offset = 0;
      return;
    }
  } catch (e) {
    if (seq === rev) error.value = String(e);
  } finally {
    if (seq === rev) loading.value = false;
  }
}
function schedule(delay = 0) {
  window.clearTimeout(timer);
  rev++;
  timer = window.setTimeout(load, delay);
}
watch(
  () => JSON.stringify(q),
  (value, old) =>
    schedule(JSON.parse(value).search !== JSON.parse(old).search ? 170 : 0),
);
watch(today, () => {
  if (q.period === "本年" && !q.until) {
    q.from = today.value.slice(0, 4) + "-01-01";
    schedule();
  } else if (q.period && q.until) apply(q.period as Period);
  else schedule();
});
function change(values: Partial<ReviewQuery>) {
  if (values.from !== undefined || values.until !== undefined) q.period = "";
  Object.assign(q, values, { offset: 0, drill: "", value: "" });
  if (q.basis === "created") q.daily = false;
  if (q.basis === "completed" && q.status === "pending") q.status = "all";
}
function apply(p: Period) {
  change({ ...preset(p, today.value), period: p });
}
let previousHome: ReviewQuery | undefined,
  previousReport: ReviewQuery | undefined;
const snapshot = () => ({ ...q, tags: [...q.tags] });
function drill(kind = "", value = "") {
  if (!q.rows) {
    previousHome = snapshot();
    homeScroll = main.value?.scrollTop || 0;
  }
  Object.assign(q, { drill: kind, value, rows: true, offset: 0 });
}
async function home() {
  if (!q.rows) return;
  if (notes.value && !(await notes.value.leave())) return;
  previousReport = snapshot();
  Object.assign(q, previousHome, {
    drill: "",
    value: "",
    rows: false,
    offset: 0,
  });
  wideNotes.value = false;
  await nextTick();
  if (main.value) main.value.scrollTop = homeScroll;
}
function reportPage() {
  if (q.rows) {
    hideNotes.value = false;
    wideNotes.value = false;
    return;
  }
  revealNotes();
  if (previousReport) Object.assign(q, previousReport);
}
function revealNotes() {
  hideNotes.value = false;
  if (!q.rows) drill();
}
async function openNote(id: string) {
  if (!id) return;
  revealNotes();
  await nextTick();
  await notes.value?.open(id);
}
async function generate() {
  if (invalid.value) return;
  try {
    const n = await api<Note>("ReviewDraft", { ...q });
    n.title = n.title.replace("工作复盘", summaryTitle.value);
    n.content = n.content.replace("工作复盘", summaryTitle.value);
    revealNotes();
    await nextTick();
    await notes.value?.create(n);
  } catch (e) {
    error.value = String(e);
  }
}
async function editTask(t: Pick<NoteLink, "id" | "rootId">) {
  try {
    const tree = await api<Task[]>("ReadTree", t.rootId);
    const fresh = tree.find((n) => n.id === t.id);
    if (!fresh) throw new Error("任务已被移除");
    s.snapshot.tasks = [
      ...s.snapshot.tasks.filter((n) => n.rootId !== t.rootId),
      ...tree,
    ];
    editor.value = fresh;
  } catch (e) {
    error.value = String(e);
  }
}
function finishEditing() {
  editor.value = null;
  schedule();
  void notes.value?.refreshLinks();
}
const openEvent = (event: Event) =>
  openNote((event as CustomEvent<string>).detail);
async function takeNote() {
  if (!previewMode) await openNote(await api<string>("TakeReviewNote"));
}
const stops: Promise<() => void>[] = [];
let stale = false;
function resume() {
  if (!stale || document.hidden) return;
  stale = false;
  schedule();
  void notes.value?.refresh();
}
onMounted(async () => {
  document.addEventListener("visibilitychange", resume);
  window.addEventListener("focus", resume);
  window.addEventListener("review:note", openEvent);
  stops.push(
    listen("todo:changed", () => {
      if (document.hidden) {
        stale = true;
        return;
      }
      schedule(120);
      notes.value?.refresh();
    }),
  );
  stops.push(listen("todo:open-note", takeNote));
  void load();
  await Promise.all(stops);
  await openNote(new URLSearchParams(location.search).get("noteId") || "");
  await takeNote();
});
onUnmounted(() => {
  rev++;
  window.clearTimeout(timer);
  window.removeEventListener("review:note", openEvent);
  document.removeEventListener("visibilitychange", resume);
  window.removeEventListener("focus", resume);
  stops.forEach((p) => void p.then((fn) => fn()));
  stopResize();
});
let dragStart: { x: number; width: number; ratio: number } | undefined;
function resize(e: PointerEvent) {
  if (e.button !== 0 || !split.value) return;
  dragStart = {
    x: e.clientX,
    width: split.value.clientWidth,
    ratio: noteWidth.value,
  };
  (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
}
function moveResize(e: PointerEvent) {
  if (dragStart)
    noteWidth.value = Math.max(
      25,
      Math.min(
        50,
        dragStart.ratio - ((e.clientX - dragStart.x) / dragStart.width) * 100,
      ),
    );
}
function stopResize() {
  if (dragStart) {
    dragStart = undefined;
    void s.setting("reviewNoteWidth", String(Math.round(noteWidth.value)));
  }
}
function keyboardResize(e: KeyboardEvent) {
  if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
    e.preventDefault();
    noteWidth.value = Math.max(
      25,
      Math.min(50, noteWidth.value + (e.key === "ArrowLeft" ? 2 : -2)),
    );
    void s.setting("reviewNoteWidth", String(noteWidth.value));
  }
}
</script>
<template>
  <section class="review-window rv">
    <aside class="review-nav" aria-label="复盘菜单">
      <button
        :class="{ active: !q.rows }"
        aria-label="首页"
        title="查看任务统计"
        @click="home"
      >
        <House :size="16" /><span>首页</span>
      </button>
      <button
        :class="{ active: q.rows }"
        aria-label="复盘"
        title="任务总览和复盘笔记"
        @click="reportPage"
      >
        <NotebookPen :size="16" /><span>复盘</span>
      </button>
    </aside>
    <main
      ref="main"
      class="review-main"
      :class="{ 'review-report-page': q.rows }"
      :aria-busy="loading"
    >
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <template v-if="!q.rows">
        <header class="rv-header">
          <h1>任务统计</h1>
          <small>截至 {{ q.until || today }}</small>
          <button
            class="rv-write"
            :disabled="invalid"
            aria-label="生成复盘笔记"
            title="用筛选结果生成可编辑的复盘笔记"
            @click="generate"
          >
            <FilePenLine :size="14" />生成{{ summaryTitle }}
          </button>
        </header>
        <ReviewFilters
          :query="q"
          :today="today"
          home
          @change="change"
          @preset="apply"
        />
        <p v-if="invalid" class="error">开始日期不能晚于结束日期</p>
        <ReviewDashboard
          v-else-if="report"
          :report="report"
          :query="q"
          @drill="drill"
        />
        <p v-else-if="loading" class="muted small">正在整理复盘数据…</p>
      </template>
      <div
        v-else
        ref="split"
        class="review-split"
        :class="{ 'rv-writing': wideNotes, 'rv-report-only': hideNotes }"
        :style="{
          gridTemplateColumns:
            wideNotes || hideNotes
              ? 'minmax(0,1fr)'
              : `minmax(0,1fr) 8px minmax(280px,${noteWidth}%)`,
        }"
      >
        <section v-show="!wideNotes" class="task-report">
          <header class="report-heading rv-header">
            <button class="icon-button" aria-label="返回任务统计" @click="home">
              <ArrowLeft :size="15" />
            </button>
            <h1>任务总览</h1>
            <small
              >{{ report?.matches || 0 }} {{ q.daily ? "次" : "项" }}</small
            >
            <button
              class="rv-write"
              aria-label="生成复盘笔记"
              :disabled="invalid"
              title="把筛选结果写入笔记"
              @click="generate"
            >
              <FilePenLine :size="14" />生成复盘
            </button>
            <button
              class="icon-button"
              :aria-label="hideNotes ? '展开笔记栏' : '收起笔记栏'"
              @click="hideNotes = !hideNotes"
            >
              <PanelRightOpen v-if="hideNotes" :size="15" /><PanelRightClose
                v-else
                :size="15"
              />
            </button>
          </header>
          <ReviewFilters
            :query="q"
            :today="today"
            :home="false"
            @change="change"
            @preset="apply"
          />
          <p v-if="invalid" class="error">开始日期不能晚于结束日期</p>
          <div v-if="q.drill" class="rv-drill">
            <button :aria-label="'移除筛选 ' + drillLabel" @click="drill()">
              {{ drillLabel }}<X :size="12" />
            </button>
            <span>来自统计图</span>
          </div>
          <template v-if="report && !invalid">
            <p v-if="!report.matches" class="muted rv-no-matches">
              没有匹配的任务
            </p>
            <div v-for="t in report.rows" :key="t.id" class="rv-report-row">
              <button
                class="report-task"
                :title="'查看或调整 ' + t.title"
                @click="editTask(t)"
              >
                <span :class="{ done: t.completed }">{{ t.title }}</span>
                <small
                  >{{ t.child ? "子任务 · " : ""
                  }}{{
                    t.completed
                      ? "完成 " + t.completed
                      : "未完成 · 已建 " + t.age + " 天"
                  }}
                  · {{ t.date ? "计划 " + t.date : "未排期" }} ·
                  {{ t.deadline ? "原截止 " + t.deadline : "未设截止"
                  }}{{ t.late ? " · 逾期完成" : "" }}</small
                >
                <small v-if="t.minutes || t.seconds"
                  >预计 {{ duration(t.minutes * 60) }} · 净专注
                  {{ duration(t.seconds)
                  }}{{
                    t.minutes
                      ? " · 差值 " + duration(t.seconds - t.minutes * 60)
                      : ""
                  }}</small
                >
                <span v-if="t.tagIds?.length" class="task-tags"
                  ><small
                    v-for="tag in s.tags.filter((x) => t.tagIds.includes(x.id))"
                    :key="tag.id"
                    class="tag-chip"
                    :style="tagStyle(tag)"
                    >{{ tag.name }}</small
                  ></span
                >
              </button>
              <button
                v-if="!t.completed"
                class="icon-button"
                aria-label="重新安排任务"
                :title="'重新安排 ' + t.title"
                @click="editTask(t)"
              >
                <CalendarDays :size="15" />
              </button>
              <button
                v-if="!hideNotes && notes?.hasEditor"
                class="icon-button"
                :aria-label="'在笔记中引用 ' + t.title"
                @click="notes?.insertReference(t.logicalId)"
              >
                <Link2 :size="15" />
              </button>
            </div>
            <div v-if="report.matches > 50" class="rv-pages">
              <button
                class="icon-button"
                aria-label="上一页任务报告"
                :disabled="!q.offset"
                @click="q.offset -= 50"
              >
                <ChevronLeft :size="15" />
              </button>
              {{ q.offset + 1 }} – {{ q.offset + report.rows.length }} /
              {{ report.matches }}
              <button
                class="icon-button"
                aria-label="下一页任务报告"
                :disabled="q.offset + 50 >= report.matches"
                @click="q.offset += 50"
              >
                <ChevronRight :size="15" />
              </button>
            </div>
          </template>
        </section>
        <div
          v-show="!hideNotes && !wideNotes"
          class="review-resizer"
          role="separator"
          tabindex="0"
          aria-label="调整笔记区域宽度"
          :aria-valuenow="Math.round(noteWidth)"
          aria-valuemin="25"
          aria-valuemax="50"
          aria-orientation="vertical"
          @pointerdown="resize"
          @pointermove="moveResize"
          @pointerup="stopResize"
          @pointercancel="stopResize"
          @keydown="keyboardResize"
        />
        <NoteLibrary
          v-show="!hideNotes"
          ref="notes"
          :wide="wideNotes"
          @wide="wideNotes = !wideNotes"
          @task="editTask"
          @change="schedule()"
        />
      </div>
    </main>
    <TaskEditor v-if="editor" :task="editor" @close="finishEditing" />
  </section>
</template>
