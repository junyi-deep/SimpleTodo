<script setup lang="ts">
import { ref, computed, watch, onMounted, nextTick, onUnmounted } from "vue";
import {
  CalendarCheck2,
  Star,
  X,
  ChevronRight,
  ChevronDown,
  ArrowRight,
} from "lucide-vue-next";
import { api, confirmAction } from "../api";
import { useTodo } from "../stores/todo";
import { type Task, type Snapshot, shiftDay } from "../api/types";
import {
  type Availability,
  clock,
  keyOf,
  dateOf,
  startOf,
  endOf,
  delta,
  shiftClock,
} from "../composables/calendar";
import CustomSelect from "./CustomSelect.vue";
interface DueStep {
  task: Task;
  parent: string;
  rootVersion: string;
  until: number | null;
}
interface DailyPlan {
  priority: string[];
  overrides: Record<string, boolean>;
  next: string;
  due: DueStep[];
}
const s = useTodo(),
  dialog = ref<HTMLDialogElement>(),
  trigger = ref<HTMLButtonElement>(),
  plan = ref<DailyPlan>(),
  availability = ref<Availability>(),
  tab = ref("priority"),
  loading = ref(false),
  open = ref(false),
  date = ref(""),
  error = ref(""),
  busy = ref(false),
  moveID = ref(""),
  newDay = ref(""),
  override = ref(""),
  overrides = ref("rest"),
  tasks = ref<Task[]>([]),
  processed = ref(new Set<string>()),
  disclosure = ref(false);
const picked = computed(() =>
    (plan.value?.priority || []).filter((id) =>
      pending.value.some((t) => keyOf(t) === id),
    ),
  ),
  pending = computed(() => tasks.value.filter((t) => t.status === "pending"));
const workdays = computed(() => s.boot?.settings.rollWorkdays === "true");
const tomorrow = computed(() =>
  workdays.value && plan.value?.next
    ? plan.value.next
    : shiftDay(date.value || s.date, 1),
);
const remaining = computed(() =>
  pending.value.filter((t) => !processed.value.has(keyOf(t))),
);
const capacity = computed(
  () => (availability.value?.minutes || 0) - (s.snapshot.counts.minutes || 0),
);
let sequence = 0;
async function refresh(full = false) {
  const n = ++sequence,
    day = date.value || s.date;
  try {
    const out = await api<DailyPlan>("DailyPlan", day);
    if (n !== sequence) return;
    plan.value = out;
    if (!full) return;
    const [snapshot, hours] = await Promise.all([
      api<Snapshot>("Query", { view: "day", date: day, limit: 10000 }),
      api<Availability>("CalendarAvailability", day),
    ]);
    if (n !== sequence) return;
    tasks.value = snapshot.tasks.filter((t) => !t.parentId);
    availability.value = hours;
  } catch (e) {
    if (n === sequence) error.value = String(e);
  }
}
watch([() => s.snapshot.revision, () => s.date], () => {
  if (open.value) void refresh(true);
});
async function show() {
  error.value = "";
  moveID.value = "";
  processed.value.clear();
  tab.value = "priority";
  date.value = s.date;
  newDay.value = shiftDay(date.value, 1);
  override.value = newDay.value;
  open.value = true;
  loading.value = true;
  await nextTick();
  dialog.value?.showModal();
  await refresh(true);
  if (plan.value?.due.length) tab.value = "steps";
  loading.value = false;
}
function close() {
  if (busy.value) return;
  dialog.value?.close();
  open.value = false;
  nextTick(() => trigger.value?.focus());
}
onUnmounted(() => {
  sequence++;
});
async function mutate(fn: () => Promise<unknown>) {
  if (busy.value) return false;
  busy.value = true;
  error.value = "";
  try {
    await fn();
    await s.load();
    await refresh(true);
    return true;
  } catch (e) {
    error.value = String(e);
    return false;
  } finally {
    busy.value = false;
  }
}
async function priority(t: Task) {
  const keys = picked.value.includes(keyOf(t))
    ? picked.value.filter((id) => id !== keyOf(t))
    : [...picked.value, keyOf(t)];
  const ids = keys
    .map((k) => tasks.value.find((t) => keyOf(t) === k)?.id)
    .filter(Boolean);
  await mutate(() => api("DayPriority", date.value, ids));
}
function prepare(t: Task) {
  moveID.value = moveID.value === t.id ? "" : t.id;
  newDay.value = tomorrow.value;
}
async function handle(t: Task, action: string) {
  if (busy.value) return;
  const c = { ...s.command(t), expectedVersion: t.version };
  if (
    action === "end" &&
    !(await confirmAction(
      "完成「" + t.title + "」及其子任务，并停止后续计划？",
    ))
  )
    return;
  const done = await mutate(async () => {
    if (action === "skip") return api("SkipDay", c);
    if (action === "end") return api("Complete", { ...c, completed: true });
    if (action === "pause") {
      return api("Update", {
        ...c,
        title: t.title,
        description: t.description || "",
        color: t.color || "none",
        date: t.date,
        postpone: t.postpone,
        remindAt: t.remindAt,
        reminderTime: t.reminderTime,
        details: {
          ...(t.details || {}),
          waitingFor: t.details?.waitingFor || "暂停",
          followUp: "",
        },
      });
    }
    if (action === "move") {
      if (!newDay.value || newDay.value === t.date)
        throw new Error("请选择其他日期");
      const span = !t.endAt || dateOf(t.endAt) > dateOf(t.startAt);
      if (span)
        return api("CalendarEdit", {
          ...c,
          date: newDay.value,
          calendar: { kind: "day" },
        });
      return api("Move", { ...c, date: newDay.value, allowDailyMove: true });
    }
    if (action === "continue" && t.endAt && dateOf(t.endAt) < tomorrow.value)
      return api("SetTaskSpan", c, t.startAt, endOf(tomorrow.value));
  });
  if (done) {
    processed.value.add(keyOf(t));
    moveID.value = "";
  }
}
async function resolve(item: DueStep, action: string) {
  const t = item.task;
  const c = { ...s.command(t), expectedVersion: item.rootVersion };
  if (
    action === "end" &&
    !(await confirmAction("完成此步骤与下级任务？原日期的记录将保留。"))
  )
    return;
  await mutate(async () => {
    if (action === "end") return api("Complete", { ...c, completed: true });
    const until = item.until
      ? Math.min(endOf(tomorrow.value), item.until)
      : endOf(tomorrow.value);
    if (action === "extend" && t.endAt && until <= t.endAt)
      throw new Error("请先延长父任务的截止时间。");
    return api(
      "SetTaskSpan",
      { ...c, span: { followParent: action === "follow" } },
      t.startAt,
      until,
    );
  });
}
async function saveOverride(day: string, kind: string) {
  if (await mutate(() => api("WorkdayOverride", day, kind)))
    s.inform("已更新工作日历");
}
</script>
<template>
  <button
    ref="trigger"
    class="icon-button"
    aria-label="打开每日规划与日终整理"
    @click="show"
  >
    <CalendarCheck2 :size="15" />
  </button>
  <Teleport to="body">
    <dialog
      v-if="open"
      ref="dialog"
      class="task-settings-dialog daily-planner"
      aria-label="每日规划"
      @pointerdown.stop
      @cancel.prevent="close"
      @keydown.esc.prevent.stop="close"
    >
      <header class="dialog-header">
        <strong>每日规划</strong><small>{{ date }}</small
        ><button class="icon-button" aria-label="关闭每日规划" @click="close">
          <X :size="15" />
        </button>
      </header>
      <div class="planner-body">
        <button
          class="capacity"
          aria-label="查看工作时段与空闲"
          :aria-expanded="disclosure"
          @click="disclosure = !disclosure"
        >
          <div class="amount">
            <strong>{{ s.snapshot.counts.minutes || 0 }}</strong> /
            {{ availability?.minutes ?? "…" }} 分钟
            <span v-if="availability?.stale">· 缓存</span>
          </div>
          <span class="grow" />
          <small v-if="availability" :class="{ over: capacity < 0 }"
            >{{ capacity < 0 ? "超出 " : "剩余 "
            }}{{ Math.abs(capacity) }} 分钟</small
          >
          <ChevronDown v-if="disclosure" :size="13" /><ChevronRight
            v-else
            :size="13"
          />
        </button>
        <div class="meter">
          <i
            :style="{
              width:
                Math.min(
                  100,
                  ((s.snapshot.counts.minutes || 0) /
                    Math.max(1, availability?.minutes || 0)) *
                    100,
                ) + '%',
            }"
            :class="{ exceeded: capacity < 0 }"
          />
        </div>
        <p class="sub" v-if="disclosure">
          {{
            availability?.slots
              .map((slot) => clock(slot.start) + "–" + clock(slot.end))
              .join(" · ") || "暂无空档"
          }}<br />工作时间已扣除午休、会议和留白。可在「日终整理」选择改期。
        </p>
        <nav aria-label="规划选项">
          <button
            v-for="option in [
              ['priority', '三件要事'],
              ['close', '日终整理'],
              ['steps', '需处理'],
              ['workdays', '调休'],
            ]"
            :key="option[0]"
            :aria-pressed="tab === option[0]"
            @click="
              tab = option[0];
              moveID = '';
            "
          >
            {{ option[1] }}
            <small v-if="option[0] === 'steps' && plan?.due.length">{{
              plan.due.length
            }}</small>
          </button>
        </nav>
        <div class="entries">
          <p v-if="loading" class="sub">读取计划…</p>
          <template v-else-if="tab === 'priority'">
            <p class="sub">只对当天生效 · 已选 {{ picked.length }} / 3</p>
            <button
              v-for="t in [...pending].sort(
                (a, b) =>
                  Number(picked.includes(keyOf(b))) -
                  Number(picked.includes(keyOf(a))),
              )"
              :key="t.id"
              class="priority"
              :aria-pressed="picked.includes(keyOf(t))"
              :data-tip="
                picked.includes(keyOf(t)) ? '移出今日要事' : '加入今日要事'
              "
              :disabled="
                busy || (picked.length >= 3 && !picked.includes(keyOf(t)))
              "
              @click="priority(t)"
            >
              <Star
                :size="14"
                :fill="picked.includes(keyOf(t)) ? 'currentColor' : 'none'"
              /><span>{{ t.title }}</span
              ><small v-if="t.details?.estimate"
                >{{ t.details.estimate }} 分钟</small
              >
            </button>
            <p v-if="!pending.length" class="sub">没有待办任务。</p>
          </template>
          <template v-else-if="tab === 'close'">
            <p class="sub">
              继续至 {{ tomorrow }}，或处理剩余
              {{ remaining.length }} 项。暂停后可在等待列表恢复。
            </p>
            <div class="entry" v-for="t in remaining" :key="t.id">
              <div class="title">
                {{ t.title
                }}<small v-if="t.details?.estimate"
                  >{{ t.details.estimate }} 分钟</small
                >
              </div>
              <div class="actions">
                <button :disabled="busy" @click="handle(t, 'continue')">
                  继续
                </button>
                <button :disabled="busy" @click="prepare(t)">改期</button>
                <button :disabled="busy" @click="handle(t, 'pause')">
                  暂停
                </button>
                <button :disabled="busy" @click="handle(t, 'end')">完成</button>
                <button
                  v-if="!t.endAt || dateOf(t.endAt) > date"
                  :disabled="busy"
                  @click="handle(t, 'skip')"
                >
                  跳过当天
                </button>
              </div>
              <div v-if="moveID === t.id" class="actions">
                <input
                  type="date"
                  v-model="newDay"
                  aria-label="改期至"
                /><button :disabled="busy" @click="handle(t, 'move')">
                  确认改期
                </button>
              </div>
            </div>
          </template>
          <template v-else-if="tab === 'steps'">
            <p class="sub">
              独立排期且到期的未完成步骤，按当天计划处理，不改写之前日期。
            </p>
            <div v-for="item in plan?.due" :key="item.task.id" class="entry">
              <div class="title">{{ item.task.title }}</div>
              <small
                >{{ item.parent }} · {{ dateOf(item.task.endAt!) }} 到期</small
              >
              <div class="actions">
                <button :disabled="busy" @click="resolve(item, 'extend')">
                  续期</button
                ><button :disabled="busy" @click="resolve(item, 'follow')">
                  跟随父任务</button
                ><button :disabled="busy" @click="resolve(item, 'end')">
                  完成步骤
                </button>
              </div>
            </div>
            <p v-if="!plan?.due.length" class="sub">没有待处理步骤。</p>
          </template>
          <template v-else>
            <label class="check-label"
              ><input
                type="checkbox"
                :checked="workdays"
                @change="
                  s.setting(
                    'rollWorkdays',
                    String(($event.target as HTMLInputElement).checked),
                  )
                "
              />自动延期仅落在工作日</label
            >
            <p class="sub">
              下一个工作日
              {{ plan?.next }}。优先使用手动调休，再使用本机节假日和周末。
            </p>
            <div class="actions">
              <input
                type="date"
                v-model="override"
                aria-label="调休日期"
              /><CustomSelect v-model="overrides" aria-label="工作日类型"
                ><option value="rest">休息日</option>
                <option value="workday">工作日</option></CustomSelect
              ><button
                :disabled="busy || !override"
                @click="saveOverride(override, overrides)"
              >
                添加
              </button>
            </div>
            <div
              v-for="(working, day) in plan?.overrides"
              :key="day"
              class="entry title"
            >
              {{ day }} · {{ working ? "工作日" : "休息日"
              }}<button
                class="icon-button"
                :aria-label="'移除调休 ' + day"
                @click="saveOverride(day, 'default')"
              >
                <X :size="13" />
              </button>
            </div>
          </template>
        </div>
        <p v-if="error" role="alert" class="error">{{ error }}</p>
      </div>
    </dialog>
  </Teleport>
</template>
<style scoped>
.daily-planner {
  width: min(430px, calc(100vw - 24px));
  max-height: min(620px, calc(100vh - 24px));
  overflow: hidden;
}
.dialog-header small {
  color: var(--muted);
  margin-left: 10px;
  margin-right: auto;
  font-size: 11px;
}
.planner-body {
  display: flex;
  flex-direction: column;
  min-height: 0;
  padding: 14px 16px 16px;
  font-size: 12px;
}
.capacity,
.entry .title,
.title,
.priority,
.actions {
  display: flex;
  align-items: center;
  gap: 7px;
}
.capacity {
  width: 100%;
}
.amount strong {
  color: var(--text);
  font-size: 17px;
  font-variant-numeric: tabular-nums;
}
.amount,
.capacity small,
small,
.sub {
  color: var(--muted);
  font-size: 11px;
}
.sub {
  line-height: 1.7;
  margin: 4px 0 10px;
}
.capacity .over {
  color: var(--danger);
}
.meter {
  background: var(--secondary);
  border-radius: 3px;
  height: 4px;
  margin: 7px 0 14px;
  overflow: hidden;
}
.meter i {
  height: 100%;
  display: block;
  background: var(--text);
}
.meter i.exceeded {
  background: var(--danger);
}
nav {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 2px;
  padding: 3px;
  background: var(--secondary);
  border-radius: 7px;
  margin-bottom: 9px;
}
nav button {
  font-size: 11px;
  padding: 5px 1px;
  border-radius: 5px;
  color: var(--muted);
}
nav button[aria-pressed="true"] {
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 1px 3px #0001;
}
.entries {
  overflow: auto;
  max-height: min(370px, calc(100vh - 245px));
  min-height: 100px;
}
.priority {
  padding: 8px 6px;
  border-radius: 5px;
  width: 100%;
  text-align: left;
  overflow-wrap: anywhere;
}
.priority:hover,
.actions button:hover {
  background: var(--secondary);
}
.priority svg {
  color: var(--quiet);
  flex-shrink: 0;
}
.priority[aria-pressed="true"] svg {
  color: var(--action-reminder);
}
.priority small,
.title small,
.title button {
  margin-left: auto;
  white-space: nowrap;
}
.entry {
  padding: 10px 2px;
  border-bottom: 1px solid var(--border-subtle);
  overflow-wrap: anywhere;
}
.entry .title {
  margin-bottom: 4px;
}
.actions {
  margin-top: 6px;
  flex-wrap: wrap;
  gap: 4px;
}
.actions button {
  padding: 4px 7px;
  border-radius: 5px;
  color: var(--text);
  font-size: 11px;
  background: var(--inset);
  border: 1px solid var(--border-subtle);
}
.actions input {
  padding: 5px;
  min-width: 100px;
  max-width: 140px;
  border-radius: 5px;
  border: 1px solid var(--border);
}
</style>
