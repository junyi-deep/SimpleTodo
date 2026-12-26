<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from "vue";
import {
  Timer,
  Clock3,
  Play,
  Pause,
  Square,
  History,
  ArrowUp,
  ArrowDown,
  Check,
  ListOrdered,
  SkipForward,
  Plus,
  PenLine,
  Coffee,
  ChevronLeft,
  ChevronRight,
  X,
} from "lucide-vue-next";
import { api, previewMode, confirmAction, listen } from "../api";
import { dayString, shiftDay, type Focus, type Task } from "../api/types";
import { localMinute } from "../composables/taskTime";
import {
  type FocusChoice,
  type TimeItem,
  formatDuration,
} from "../composables/timeTools";
import { useTodo } from "../stores/todo";
import CustomSelect from "./CustomSelect.vue";
import CountdownPanel from "./CountdownPanel.vue";
const s = useTodo();
const mode = ref<"focus" | "countdown" | "history">("focus"),
  targetID = ref("");
const focus = computed(() => s.boot?.focus),
  active = computed(() =>
    ["running", "paused"].includes(focus.value?.state || ""),
  );
const minutes = ref(Number(s.boot?.settings.focusMinutes || 25)),
  taskID = ref(""),
  choices = ref<FocusChoice[]>([]),
  queue = ref<FocusChoice[]>([]),
  now = ref(Date.now());
const cycle = ref(Number(localStorage.getItem("focus.cycle") || 0)),
  intervals = ref(localStorage.getItem("focus.breaks") === "1");
const dismissed = ref(localStorage.getItem("focus.finished") || ""),
  historyDay = ref(dayString(new Date())),
  history = ref<Focus[]>([]),
  queueOpen = ref(false);
const done = computed(() =>
  !active.value && focus.value && focus.value.id !== dismissed.value
    ? focus.value
    : undefined,
);
const nextBreak = computed(() =>
  cycle.value > 0 && cycle.value % 4 === 0 ? 15 : 5,
);
const remaining = computed(() =>
  focus.value?.state === "running"
    ? Math.max(0, Math.ceil((focus.value.deadline - now.value) / 1000))
    : focus.value?.state === "paused"
      ? focus.value.remaining
      : done.value
        ? done.value.netSeconds
        : minutes.value * 60,
);
const clock = computed(() =>
  [Math.floor(remaining.value / 60), remaining.value % 60]
    .map((n) => String(n || 0).padStart(2, "0"))
    .join(":"),
);
const progress = computed(() =>
  active.value && focus.value
    ? Math.max(0, 1 - remaining.value / focus.value.duration)
    : done.value
      ? 1
      : 0,
);
const pending = computed(() =>
  choices.value.filter((c) => !c.queued && c.date === s.boot?.today),
);
const selected = computed(() =>
  choices.value.find((t) => t.id === taskID.value),
);
const searchable = ref<FocusChoice[]>([]);
const results = computed(() => {
  const list = searchable.value.length ? searchable.value : choices.value;
  return selected.value && !list.some((x) => x.id === selected.value!.id)
    ? [...list, selected.value]
    : list;
});
const labels = computed(() => {
  const counts = new Map<string, number>();
  for (const c of results.value)
    counts.set(c.title, (counts.get(c.title) || 0) + 1);
  return results.value.map((c) => ({
    ...c,
    label:
      c.path || (counts.get(c.title) || 0) > 1 || c.date !== s.boot?.today
        ? [c.title, c.path, c.date || "待整理"].filter(Boolean).join(" · ")
        : c.title,
  }));
});
let timer: ReturnType<typeof setInterval> | undefined,
  searchTimer: ReturnType<typeof setTimeout>,
  unlisten: (() => void) | undefined,
  metaPending = false,
  token = 0;
async function search(text: string) {
  clearTimeout(searchTimer);
  const id = ++token;
  if (!text || choices.value.length < 500) {
    searchable.value = [];
    return;
  }
  searchTimer = setTimeout(async () => {
    try {
      const hits = await api<FocusChoice[]>("FocusChoices", text);
      if (id === token) searchable.value = hits;
    } catch (e) {
      s.error = String(e);
    }
  }, 130);
}
async function loadChoices() {
  const fresh = await api<FocusChoice[]>("FocusChoices", "");
  const kept = selected.value;
  if (fresh.length >= 500 && kept && !fresh.some((t) => t.id === kept.id))
    fresh.push(kept);
  choices.value = fresh;
  if (taskID.value && !selected.value) taskID.value = "";
  queue.value = choices.value.filter((x) => x.queued);
  if (!taskID.value && queue.value.length) taskID.value = queue.value[0].id;
}
watch(
  taskID,
  (id) => {
    const extra = searchable.value.find((t) => t.id === id);
    if (extra && !selected.value) choices.value.push(extra);
  },
  { flush: "sync" },
);
function refetch() {
  if (document.hidden || mode.value !== "focus" || active.value) return;
  void loadChoices().catch((e) => (s.error = String(e)));
}
watch(() => s.snapshot.revision, refetch);
async function historyLoad() {
  history.value = await api<Focus[]>("FocusHistory", historyDay.value);
}
watch(historyDay, historyLoad);
watch(mode, async (m) => {
  if (m === "history") await historyLoad();
  else if (m === "focus") await loadChoices();
});
watch(
  () => focus.value?.state,
  async (state, previous) => {
    if (
      state === "completed" &&
      focus.value &&
      !focus.value.isBreak &&
      previous === "running"
    ) {
      cycle.value++;
      localStorage.setItem("focus.cycle", String(cycle.value));
    }
    if (state === "completed" || state === "stopped") {
      taskID.value = "";
      await loadChoices();
    }
  },
);
watch(
  () => s.boot?.today,
  () => {
    if (s.boot && !active.value)
      minutes.value = Number(s.boot.settings.focusMinutes || 25);
  },
);
watch(intervals, (v) => localStorage.setItem("focus.breaks", v ? "1" : "0"));
function keep() {
  dismissed.value = focus.value?.id || "";
  localStorage.setItem("focus.finished", dismissed.value);
}
async function finishTask() {
  if (!done.value?.taskId) return;
  await s.run(() => api("CompleteTimeTask", done.value!.taskId));
  if (!s.error) {
    keep();
    await loadChoices();
    s.inform("已完成关联任务");
  }
}
async function action(kind: string, n = minutes.value, id = taskID.value) {
  if (s.saving) return;
  if (
    kind === "stop" &&
    !(await confirmAction("结束这段计时？已投入的时间会保留。"))
  )
    return;
  const f = await s.run(() => api<Focus>("Focus", kind, n, id || null));
  if (!f) return;
  now.value = Date.now();
  await s.metadata();
  if (f.state === "running" && kind !== "resume") {
    taskID.value = "";
    await loadChoices();
    await s.requestNotifications();
  }
}
async function saveQueue(items: FocusChoice[]) {
  await s.run(() =>
    api(
      "SaveFocusQueue",
      items.map((c) => c.id),
    ),
  );
  await loadChoices();
}
function move(i: number, direction: number) {
  const q = [...queue.value];
  const item = q.splice(i, 1)[0];
  q.splice(i + direction, 0, item);
  return saveQueue(q);
}
function choose(id: string) {
  taskID.value = id;
  queueOpen.value = false;
  keep();
}
async function away(deduct: boolean, id = focus.value?.id) {
  if (!id) return;
  await s.run(() => api("ResolveAway", id, deduct));
  await s.metadata();
  if (mode.value === "history") await historyLoad();
}
type Correction = {
  id: string;
  time: string;
  seconds: number;
  taskId: string;
  title: string;
};
const correction = ref<Correction>();
function edit(f?: Focus) {
  const last = localMinute(Date.now() - 25 * 60000);
  correction.value = {
    id: f?.id || "",
    time: f
      ? localMinute(f.startedAt)
      : historyDay.value === dayString(new Date())
        ? last
        : historyDay.value + "T" + last.slice(11),
    seconds: f?.netSeconds || 1500,
    taskId: f?.taskId || "",
    title: f?.title || "",
  };
}
async function saveCorrection() {
  const c = correction.value;
  if (!c) return;
  await s.run(() =>
    api("CorrectFocus", {
      id: c.id,
      taskId: c.taskId || null,
      seconds: c.seconds,
      startedAt: new Date(c.time).getTime(),
    }),
  );
  if (!s.error) {
    if (!c.id) historyDay.value = c.time.slice(0, 10);
    correction.value = undefined;
    await historyLoad();
    await s.metadata();
  }
}
async function openItem() {
  const query = new URLSearchParams(location.search);
  const item = previewMode
    ? query.has("countdown")
      ? { kind: "countdown", id: query.get("countdown")! }
      : query.has("focus")
        ? { kind: "focus", id: query.get("focus")! }
        : null
    : await api<TimeItem | null>("TakeTimeItem");
  if (!item) return;
  await s.metadata();
  if (item.kind === "countdown") {
    targetID.value = item.id;
    mode.value = "countdown";
    return;
  }
  mode.value = "focus";
  if (!item.id) return;
  if (active.value) {
    s.inform("已有计时，仍保留原有任务");
    return;
  }
  await loadChoices();
  if (!choices.value.some((t) => t.id === item.id)) {
    const root = await api<Task>("FindTask", item.id);
    const tasks = await api<Task[]>("ReadTree", root.id);
    const t = tasks.find((t) => t.id === item.id);
    if (!t || t.status !== "pending") {
      s.inform("此项已完成或已删除");
      return;
    }
    choices.value.unshift({
      id: t.id,
      title: t.title,
      path: t.parentId ? root.title : "",
      date: root.date || "",
      queued: false,
    });
  }
  choose(item.id);
}
// A hidden or idle panel has no changing text. Start a timer only when
// needed and always recalculate from the real deadline on return.
async function updateClock() {
  now.value = Date.now();
  if (focus.value?.state === "running" && !remaining.value && !metaPending) {
    metaPending = true;
    try {
      await s.metadata();
    } catch (e) {
      s.error = String(e);
    } finally {
      metaPending = false;
    }
  }
}
function resetClock() {
  clearInterval(timer);
  if (document.hidden) return;
  void updateClock();
  if (mode.value === "countdown" || focus.value?.state === "running")
    timer = setInterval(updateClock, 1000);
}
watch([mode, () => focus.value?.state], resetClock);
onMounted(async () => {
  window.addEventListener("focus", refetch);
  document.addEventListener("visibilitychange", resetClock);
  resetClock();
  try {
    await loadChoices();
    unlisten = await listen("todo:time-item", openItem);
    await openItem();
  } catch (e) {
    s.error = String(e);
  }
});
onUnmounted(() => {
  window.removeEventListener("focus", refetch);
  document.removeEventListener("visibilitychange", resetClock);
  clearInterval(timer);
  clearTimeout(searchTimer);
  unlisten?.();
});
</script>

<template>
  <section class="focus-page time-center" v-motion="mode">
    <nav class="segmented" aria-label="计时工具">
      <button
        :class="{ active: mode === 'focus' }"
        title="专注时钟与队列"
        @click="mode = 'focus'"
      >
        <Timer :size="14" />专注时钟
      </button>
      <button
        :class="{ active: mode === 'countdown' }"
        title="事项倒计时与重要日"
        @click="mode = 'countdown'"
      >
        <Clock3 :size="14" />事项倒计时
      </button>
      <button
        :class="{ active: mode === 'history' }"
        title="按天查看并修正专注记录"
        @click="mode = 'history'"
      >
        <History :size="14" />记录
      </button>
    </nav>
    <CountdownPanel
      v-if="mode === 'countdown'"
      :target-id="targetID"
      :now="now"
      @handled="targetID = ''"
    />
    <template v-else-if="mode === 'focus'">
      <div v-if="focus?.awaySeconds" class="away-note">
        <p>
          离席 {{ formatDuration(focus.awaySeconds) }}，这段时间计入专注吗？
        </p>
        <button class="button" @click="away(false)">保留</button
        ><button class="button primary" @click="away(true)">
          扣除离席时间
        </button>
      </div>
      <section class="time-face">
        <div class="clock-rim" :style="{ '--degree': progress * 360 + 'deg' }">
          <div>
            <small>{{
              active
                ? focus?.state === "paused"
                  ? "已暂停"
                  : focus?.isBreak
                    ? "休息中"
                    : "专注中"
                : done
                  ? done.isBreak
                    ? "本次休息"
                    : "本次净专注"
                  : "计划时长"
            }}</small>
            <strong class="clock-digits" role="timer" aria-live="off">{{
              clock
            }}</strong>
            <small>{{
              active
                ? formatDuration(focus!.duration) + " 计时"
                : done
                  ? done.state === "completed"
                    ? "已完成"
                    : "已结束"
                  : "分钟 / 秒"
            }}</small>
          </div>
        </div>
        <p v-if="active || done" class="timer-title">{{ focus?.title }}</p>
      </section>
      <div v-if="done" class="finished-options">
        <button
          v-if="done.taskId"
          class="button primary"
          title="勾选关联任务"
          @click="finishTask"
        >
          <Check :size="14" />完成任务
        </button>
        <button
          class="button"
          title="按原任务继续专注五分钟"
          v-if="!done.isBreak"
          @click="action('extend', 5, done.taskId || '')"
        >
          <Plus :size="14" />继续 5 分钟
        </button>
        <button class="button" @click="keep">
          {{ done.taskId ? "保留待办" : "下一段" }}
        </button>
        <button
          class="button"
          title="开始建议的休息计时"
          v-if="intervals && !done.isBreak"
          @click="action('break', nextBreak, '')"
        >
          <Coffee :size="14" />{{ nextBreak === 5 ? "短休" : "长休" }}
          {{ nextBreak }} 分钟
        </button>
      </div>
      <template v-if="!active">
        <div class="focus-presets">
          <button
            v-for="n in [15, 25, 50]"
            :key="n"
            :aria-pressed="n === minutes"
            @click="
              minutes = n;
              keep();
            "
          >
            {{ n }} 分钟
          </button>
          <label
            ><input
              v-model.number="minutes"
              aria-label="自定义专注分钟数"
              type="number"
              min="1"
              max="180"
              @input="keep"
            />分钟</label
          >
        </div>
        <CustomSelect
          v-model="taskID"
          aria-label="关联任务"
          searchable
          search-placeholder="搜索专注任务"
          @search="search"
        >
          <option value="">自由专注，不关联任务</option>
          <option v-for="t in labels" :key="t.id" :value="t.id">
            {{ t.label }}
          </option>
        </CustomSelect>
      </template>
      <div class="focus-actions">
        <button
          v-if="!active"
          class="button primary"
          title="开始并记录本次专注"
          :disabled="s.saving"
          @click="action('start')"
        >
          <Play :size="15" />开始专注
        </button>
        <template v-else>
          <button
            class="button primary"
            :title="
              focus?.state === 'running' ? '暂停本次计时' : '继续本次计时'
            "
            @click="action(focus?.state === 'running' ? 'pause' : 'resume')"
          >
            <Pause v-if="focus?.state === 'running'" :size="15" /><Play
              v-else
              :size="15"
            />{{ focus?.state === "running" ? "暂停" : "继续" }}
          </button>
          <button
            class="button"
            title="结束并保留已投入时长"
            @click="action('stop')"
          >
            <Square :size="14" />结束
          </button>
        </template>
      </div>
      <p class="quiet-note">关闭窗口后继续计时，暂停时间不计入专注。</p>
      <div class="queue-title">
        <button
          :aria-expanded="queueOpen"
          title="选择今天的任务，调整专注顺序"
          @click="queueOpen = !queueOpen"
        >
          <ListOrdered :size="14" />今日队列 {{ queue.length }}
        </button>
        <label
          class="check-label"
          title="每轮建议休息 5 分钟，每 4 轮建议 15 分钟"
          ><input v-model="intervals" type="checkbox" />休息建议</label
        >
      </div>
      <section v-if="queueOpen || queue.length" class="focus-queue">
        <article v-for="(t, i) in queue" :key="t.id">
          <button
            :disabled="active"
            :title="'选择 ' + t.title"
            @click="choose(t.id)"
          >
            {{ i + 1 }}. {{ t.title }}
          </button>
          <button
            class="icon-button"
            aria-label="队列上移"
            :disabled="!i"
            @click="move(i, -1)"
          >
            <ArrowUp :size="13" />
          </button>
          <button
            class="icon-button"
            aria-label="队列下移"
            :disabled="i === queue.length - 1"
            @click="move(i, 1)"
          >
            <ArrowDown :size="13" />
          </button>
          <button
            class="icon-button"
            aria-label="跳过并移出队列"
            @click="
              taskID = '';
              saveQueue(queue.filter((c) => c.id !== t.id));
            "
          >
            <SkipForward :size="13" />
          </button>
        </article>
        <template v-if="queueOpen"
          ><button
            class="add-queue"
            v-for="item in pending"
            :key="item.id"
            :title="'加入队列 ' + item.title"
            @click="saveQueue([...queue, item])"
          >
            <Plus :size="13" />{{ item.path ? item.path + " / " : ""
            }}{{ item.title }}
          </button>
          <small v-if="!pending.length && !queue.length"
            >今天没有未完成的任务。</small
          >
        </template>
      </section>
    </template>
    <template v-else>
      <div class="day-nav">
        <button
          class="icon-button"
          aria-label="前一天"
          @click="historyDay = shiftDay(historyDay, -1)"
        >
          <ChevronLeft :size="16" />
        </button>
        <input
          v-model="historyDay"
          type="date"
          aria-label="记录日期"
          :max="dayString(new Date())"
        />
        <button
          class="icon-button"
          aria-label="后一天"
          :disabled="historyDay >= dayString(new Date())"
          @click="historyDay = shiftDay(historyDay, 1)"
        >
          <ChevronRight :size="16" />
        </button>
        <button class="button" title="新增一段已结束的专注记录" @click="edit()">
          <Plus :size="13" />补记
        </button>
      </div>
      <form
        v-if="correction"
        class="correction-form"
        @submit.prevent="saveCorrection"
      >
        <label v-if="!correction.id"
          >开始时间<input
            type="datetime-local"
            v-model="correction.time"
            required
        /></label>
        <label
          >净时长（秒）<input
            v-model.number="correction.seconds"
            type="number"
            min="1"
            max="10800"
            required
        /></label>
        <CustomSelect
          v-model="correction.taskId"
          searchable
          aria-label="修正关联任务"
          search-placeholder="搜索关联任务"
        >
          <option value="">自由专注</option>
          <option
            v-if="
              correction.taskId &&
              !labels.some((x) => x.id === correction?.taskId)
            "
            :value="correction.taskId"
          >
            {{ correction.title }}
          </option>
          <option v-for="t in labels" :key="t.id" :value="t.id">
            {{ t.label }}
          </option>
        </CustomSelect>
        <footer>
          <button
            class="icon-button"
            type="button"
            aria-label="取消修正"
            @click="correction = undefined"
          >
            <X :size="14" /></button
          ><button class="button primary">保存记录</button>
        </footer>
      </form>
      <p class="history-sum">
        净专注
        {{
          formatDuration(
            history.reduce((v, f) => v + (f.isBreak ? 0 : f.netSeconds), 0),
          )
        }}
      </p>
      <article v-for="f in history" :key="f.id" class="history-item">
        <time>{{ localMinute(f.startedAt).slice(11) }}</time>
        <div>
          <strong>{{ f.title }}</strong
          ><small
            >{{ formatDuration(f.netSeconds) }}
            {{ f.adjusted ? " · 已修正" : ""
            }}{{ f.isBreak ? " · 休息" : "" }}</small
          >
        </div>
        <button
          v-if="!f.isBreak && f.netSeconds"
          class="icon-button"
          aria-label="修正专注记录"
          @click="edit(f)"
        >
          <PenLine :size="14" />
        </button>
        <button v-if="f.awaySeconds" class="button" @click="away(true, f.id)">
          扣除离席
        </button>
      </article>
      <p v-if="!history.length" class="quiet-note">这一天没有计时记录。</p>
    </template>
  </section>
</template>

<style scoped>
.time-center.focus-page {
  display: block;
  overflow: auto;
  padding: 12px clamp(12px, 4vw, 22px) 20px;
  min-height: 0;
  text-align: center;
  container-type: inline-size;
}
.time-center > nav {
  margin-bottom: 12px;
  gap: 2px;
  position: sticky;
  top: 0;
  z-index: 3;
}
.time-center > nav button {
  font-size: 12px;
  white-space: nowrap;
  padding: 7px 4px;
  gap: 5px;
  flex: auto;
}
.time-center :deep(.custom-select) {
  min-width: 0;
  max-width: 100%;
  width: 100%;
  text-align: left;
}
.time-face {
  display: grid;
  justify-items: center;
  gap: 9px;
  padding: clamp(6px, 2vh, 22px) 0 16px;
}
.clock-rim {
  width: clamp(150px, 29vh, 218px);
  aspect-ratio: 1;
  border-radius: 100%;
  display: grid;
  padding: 3px;
  background: conic-gradient(
    var(--accent) var(--degree),
    var(--border-subtle) 0
  );
}
.clock-rim > div {
  background: var(--surface);
  border-radius: 100%;
  display: grid;
  place-content: center;
  gap: 5px;
  box-shadow: inset 0 0 0 6px var(--inset);
}
.clock-rim .clock-digits {
  font-size: clamp(34px, 6.5vh, 49px);
  font-weight: 550;
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.04em;
  line-height: 1.2;
  margin: 0;
  padding: 0;
}
.time-center small {
  color: var(--muted);
  font-size: 11px;
}
.timer-title {
  font-size: 14px;
  font-weight: 530;
  overflow-wrap: anywhere;
}
.focus-presets,
.queue-title,
.finished-options,
.day-nav,
.focus-queue article,
.history-item,
.correction-form footer,
.away-note {
  display: flex;
  align-items: center;
  gap: 6px;
}
.focus-presets {
  margin-bottom: 10px;
  text-align: left;
}
.focus-presets button {
  font-size: 12px;
  text-align: center;
  flex: 1;
  background: var(--inset);
  border: 1px solid var(--border);
  padding: 6px 0;
  border-radius: 6px;
}
.focus-presets button[aria-pressed="true"] {
  background: var(--secondary);
  border-color: var(--border-strong);
}
.focus-presets label {
  display: flex;
  align-items: center;
  gap: 5px;
  color: var(--muted);
  font-size: 11px;
}
.focus-presets input {
  width: 60px;
  padding: 4px 6px;
}
.time-center .focus-actions {
  margin: 14px 0 8px;
}
.time-center .focus-actions .button {
  padding: 8px 23px;
}
.time-center .quiet-note {
  margin: 8px 0 12px;
  font-size: 11px;
}
.queue-title {
  border-top: 1px solid var(--border);
  padding-top: 9px;
  justify-content: space-between;
  font-size: 12px;
}
.queue-title button,
.add-queue {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px;
}
.add-queue {
  width: 100%;
  text-align: left;
  font-size: 12px;
  overflow-wrap: anywhere;
}
.focus-queue {
  margin-top: 8px;
  font-size: 12px;
}
.focus-queue article button:first-child {
  text-align: left;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.focus-queue article,
.add-queue {
  border-radius: 6px;
  padding-inline: 6px;
}
.focus-queue article:hover,
.add-queue:hover,
.queue-title button:hover {
  background: var(--secondary);
}
.finished-options {
  justify-content: center;
  flex-wrap: wrap;
  margin: 0 0 12px;
}
.finished-options button {
  font-size: 11px;
  padding: 5px 7px;
}
.away-note,
.correction-form {
  padding: 10px;
  background: var(--secondary);
  border-radius: 8px;
  font-size: 12px;
  text-align: left;
}
.day-nav input {
  width: 135px;
}
.day-nav .button {
  margin-left: auto;
}
.correction-form {
  display: grid;
  gap: 10px;
  margin-top: 14px;
}
.correction-form footer {
  justify-content: flex-end;
}
.history-sum {
  text-align: left;
  font-size: 14px;
  font-weight: 550;
  margin: 20px 0 8px;
}
.history-item {
  border-top: 1px solid var(--border);
  padding: 10px 0;
  text-align: left;
  font-size: 12px;
  gap: 14px;
}
.history-item time {
  font-variant-numeric: tabular-nums;
  color: var(--muted);
}
.history-item div {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.history-item small {
  display: block;
  margin-top: 3px;
}
</style>
