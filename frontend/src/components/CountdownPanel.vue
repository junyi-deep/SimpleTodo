<script setup lang="ts">
import { ref, computed, watch } from "vue";
import {
  Plus,
  Trash2,
  Archive,
  Bell,
  BellOff,
  Copy,
  CalendarPlus,
  X,
} from "lucide-vue-next";
import { api, confirmAction } from "../api";
import { dayString, shiftDay, type Countdown } from "../api/types";
import { useTodo } from "../stores/todo";
import { localMinute } from "../composables/taskTime";
import { countdownLeft, stamp } from "../composables/timeTools";
import CustomSelect from "./CustomSelect.vue";
const props = defineProps<{ targetId: string; now: number }>(),
  emit = defineEmits<{ handled: [] }>();
const s = useTodo(),
  draft = ref<Countdown>(),
  target = ref(""),
  dates = ref<{ target: number; fire: number }[]>([]),
  error = ref("");
const prepare = ref<Countdown>(),
  steps = ref<{ days: number; title: string }[]>([]);
const blank = (): Countdown => ({
  id: "",
  name: "",
  allDay: false,
  anchorDate: "",
  anchorTime: "",
  target: 0,
  zone: "",
  frequency: "none",
  enabled: true,
  offset: 0,
  generation: 0,
  alarm: "09:00",
  shortMonth: "last",
  archived: false,
  onCalendar: false,
});
const periods = [
  ["none", "不重复"],
  ["daily", "每日"],
  ["weekly", "每周"],
  ["monthly", "每月"],
  ["yearly", "每年"],
];
function edit(c?: Countdown, copy = false) {
  error.value = "";
  prepare.value = undefined;
  draft.value = c ? { ...c } : blank();
  if (copy) {
    draft.value.id = "";
    draft.value.generation = 0;
    draft.value.archived = false;
    draft.value.enabled = false;
  }
  target.value = c ? localMinute(c.target).slice(0, c.allDay ? 10 : 16) : "";
}
watch(
  () => props.targetId,
  (id) => {
    if (!id) return;
    const c = s.boot?.countdowns.find((c) => c.id === id);
    if (c) edit(c, c.archived);
    else s.inform("该倒计时已经删除");
    emit("handled");
  },
  { immediate: true },
);
const groups = computed(() => {
  const list = (s.boot?.countdowns || [])
    .slice()
    .sort((a, b) => a.target - b.target);
  const sections = ["即将到期", "已静音", "已到期", "已归档"].map((label) => ({
    label,
    items: [] as Countdown[],
  }));
  for (const c of list)
    sections[
      c.archived
        ? 3
        : countdownLeft(c, props.now) === "已到期"
          ? 2
          : !c.enabled
            ? 1
            : 0
    ].items.push(c);
  return sections;
});
const item = computed(() =>
  draft.value
    ? {
        ...draft.value,
        target: new Date(
          target.value + (draft.value.allDay ? "T00:00:00" : ""),
        ).getTime(),
      }
    : undefined,
);
const pastReminder = computed(
  () =>
    !!draft.value?.enabled &&
    !!dates.value.length &&
    dates.value[0].fire < props.now,
);
let request = 0;
watch(
  () => [
    item.value?.target,
    item.value?.frequency,
    item.value?.offset,
    item.value?.allDay,
    item.value?.alarm,
    item.value?.shortMonth,
    item.value?.id,
  ],
  async () => {
    const seq = ++request;
    dates.value = [];
    error.value = "";
    if (!item.value?.target) return;
    try {
      const result = await api<{ target: number; fire: number }[]>(
        "CountdownPreview",
        item.value,
      );
      if (seq === request) dates.value = result;
    } catch (e) {
      if (seq === request) error.value = String(e);
    }
  },
);
async function save() {
  const c = item.value;
  if (
    !c ||
    !Number.isFinite(c.target) ||
    !c.name.trim() ||
    !dates.value.length ||
    pastReminder.value
  )
    return;
  await s.run(() => api("SaveCountdown", c));
  if (!s.error) {
    draft.value = undefined;
    await s.metadata();
    if (c.enabled) await s.requestNotifications();
  }
}
async function remove(c: Countdown) {
  if (await confirmAction("删除倒计时「" + c.name + "」？")) {
    await s.run(() => api("DeleteCountdown", c.id));
    await s.metadata();
  }
}
async function toggle(c: Countdown) {
  if (!c.enabled) {
    try {
      const dates = await api<{ fire: number }[]>("CountdownPreview", c);
      if (dates[0]?.fire <= Date.now()) {
        edit({ ...c, enabled: true });
        return;
      }
    } catch (e) {
      s.error = String(e);
      return;
    }
  }
  await s.run(() => api("ToggleCountdown", c.id, !c.enabled));
  if (!s.error && !c.enabled) await s.requestNotifications();
  await s.metadata();
}
async function archive(c: Countdown) {
  await s.run(() =>
    api("SaveCountdown", {
      ...c,
      archived: true,
      enabled: false,
      onCalendar: false,
    }),
  );
  await s.metadata();
}
function prep(c: Countdown) {
  prepare.value = c;
  steps.value = [
    { days: 7, title: c.name + " · 准备资料" },
    { days: 1, title: c.name + " · 出发前检查" },
  ];
}
function prepDate(days: number) {
  return shiftDay(dayString(new Date(prepare.value!.target)), -days);
}
async function generate() {
  for (const step of [...steps.value]) {
    const result = await s.create(
      step.title.trim(),
      undefined,
      prepDate(step.days),
    );
    if (!result) return;
    steps.value.shift();
  }
  prepare.value = undefined;
  s.inform("已生成准备任务");
}
</script>
<template>
  <section class="countdown-panel">
    <form v-if="draft" class="date-form" @submit.prevent="save">
      <header>
        <h3>{{ draft.id ? "编辑倒计时" : "新建倒计时" }}</h3>
        <button
          class="icon-button"
          type="button"
          aria-label="关闭倒计时编辑"
          @click="draft = undefined"
        >
          <X :size="15" />
        </button>
      </header>
      <input
        aria-label="事项名称"
        v-model="draft.name"
        maxlength="500"
        required
        placeholder="事项名称"
      />
      <div class="pair">
        <label
          >目标日期{{ draft.allDay ? "" : "与时间"
          }}<input
            v-model="target"
            :type="draft.allDay ? 'date' : 'datetime-local'"
            required
        /></label>
        <label class="check-label"
          ><input
            v-model="draft.allDay"
            type="checkbox"
            @change="
              target = target
                ? draft.allDay
                  ? target.slice(0, 10)
                  : target + 'T09:00'
                : ''
            "
          />按天显示</label
        >
      </div>
      <div class="pair">
        <label
          >周期<CustomSelect v-model="draft.frequency" aria-label="倒计时周期"
            ><option v-for="[id, label] in periods" :value="id" :key="id">
              {{ label }}
            </option></CustomSelect
          ></label
        >
        <label v-if="['monthly', 'yearly'].includes(draft.frequency)"
          >日期不存在时<CustomSelect
            v-model="draft.shortMonth"
            aria-label="短月与闰日"
            ><option value="last">提前到月末</option>
            <option value="skip">跳过本期</option></CustomSelect
          ></label
        >
        <label v-else class="check-label"
          ><input v-model="draft.onCalendar" type="checkbox" />在日历显示</label
        >
      </div>
      <label
        v-if="['monthly', 'yearly'].includes(draft.frequency)"
        class="check-label"
        ><input v-model="draft.onCalendar" type="checkbox" />在日历显示</label
      >
      <label class="check-label"
        ><input v-model="draft.enabled" type="checkbox" />开启提醒</label
      >
      <div v-if="draft.enabled" class="pair">
        <label
          >提醒时间<CustomSelect
            v-model.number="draft.offset"
            aria-label="提前提醒"
          >
            <option :value="0">到点</option>
            <option :value="300">提前 5 分钟</option>
            <option :value="900">提前 15 分钟</option>
            <option :value="3600">提前 1 小时</option>
            <option
              v-for="n in [1, 2, 3, 5, 7, 14, 21, 28, 30, 60, 90]"
              :key="n"
              :value="n * 86400"
            >
              提前 {{ n % 7 === 0 ? n / 7 + " 周" : n + " 天" }}
            </option>
          </CustomSelect></label
        >
        <label v-if="draft.allDay"
          >当天时刻<input type="time" v-model="draft.alarm" required
        /></label>
      </div>
      <div v-if="dates.length" class="cycle-preview">
        <header>
          <small>目标日</small
          ><small>{{ draft.enabled ? "实际提醒" : "已静音" }}</small>
        </header>
        <div v-for="date in dates" :key="date.target">
          <span>{{ stamp(date.target).slice(0, draft.allDay ? 10 : 16) }}</span
          ><span>{{ draft.enabled ? stamp(date.fire) : "—" }}</span>
        </div>
      </div>
      <div v-if="pastReminder" class="past-warning" role="alert">
        提醒时刻已过，可调整时间或
        <button
          class="text-button"
          type="button"
          v-if="item && item.target > now && draft.offset"
          @click="draft.offset = 0"
        >
          改为到点
        </button>
        <button
          class="text-button"
          type="button"
          @click="draft.enabled = false"
        >
          先静音保存
        </button>
      </div>
      <p v-if="error" role="alert">{{ error }}</p>
      <footer>
        <button class="button" type="button" @click="draft = undefined">
          取消</button
        ><button
          class="button primary"
          :disabled="s.saving || !dates.length || pastReminder"
        >
          保存事项
        </button>
      </footer>
    </form>
    <form v-else-if="prepare" class="date-form" @submit.prevent="generate">
      <header>
        <h3>准备清单 · {{ prepare.name }}</h3>
        <button
          class="icon-button"
          type="button"
          aria-label="取消添加准备清单"
          @click="prepare = undefined"
        >
          <X :size="15" />
        </button>
      </header>
      <section v-for="(step, i) in steps" :key="i" class="prepare-step">
        <label
          >提前<input
            aria-label="提前天数"
            v-model.number="step.days"
            type="number"
            min="0"
            max="366"
            required
          />天</label
        >
        <small>{{ prepDate(step.days) }}</small>
        <button
          type="button"
          class="icon-button"
          aria-label="删除准备步骤"
          @click="steps.splice(i, 1)"
        >
          <Trash2 :size="13" />
        </button>
        <input
          aria-label="准备任务名称"
          v-model="step.title"
          required
          maxlength="500"
        />
      </section>
      <footer>
        <button
          class="button"
          type="button"
          @click="steps.push({ days: 1, title: '' })"
        >
          添加步骤</button
        ><button class="button primary" :disabled="!steps.length || s.saving">
          创建 {{ steps.length }} 个任务
        </button>
      </footer>
    </form>
    <template v-else>
      <header>
        <h3>重要日期</h3>
        <button class="button" title="新建倒计时" @click="edit()">
          <Plus :size="14" />新建
        </button>
      </header>
      <p class="quiet-note" v-if="!s.boot?.countdowns.length">
        设置生日、旅行或交付日期，在需要时提前提醒。
      </p>
      <template v-for="(section, index) in groups" :key="section.label">
        <details v-if="section.items.length" :open="index === 0">
          <summary :title="'展开或收起' + section.label">
            {{ section.label }} · {{ section.items.length }}
          </summary>
          <div class="countdown-row" v-for="c in section.items" :key="c.id">
            <button
              class="countdown-main"
              :title="c.archived ? '复制为新事项' : '编辑倒计时'"
              @click="edit(c, c.archived)"
            >
              <span
                >{{ c.name
                }}<small
                  >{{ stamp(c.target).slice(0, c.allDay ? 10 : 16) }} ·
                  {{ periods.find((p) => p[0] === c.frequency)?.[1] }}</small
                ></span
              >
              <strong>{{ countdownLeft(c, now) }}</strong>
            </button>
            <div class="countdown-actions">
              <template v-if="index < 2">
                <button
                  class="icon-button"
                  :aria-label="c.enabled ? '关闭此事项提醒' : '启用此事项提醒'"
                  @click="toggle(c)"
                >
                  <Bell v-if="c.enabled" :size="14" /><BellOff
                    v-else
                    :size="14"
                  />
                </button>
                <button
                  class="icon-button"
                  aria-label="生成准备清单"
                  @click="prep(c)"
                >
                  <CalendarPlus :size="14" />
                </button>
              </template>
              <button
                class="icon-button"
                aria-label="复制为下一次"
                @click="edit(c, true)"
              >
                <Copy :size="14" />
              </button>
              <button
                v-if="index === 2 && c.frequency === 'none'"
                class="icon-button"
                aria-label="归档已结束事项"
                @click="archive(c)"
              >
                <Archive :size="14" />
              </button>
              <button
                class="icon-button danger"
                aria-label="删除倒计时"
                @click="remove(c)"
              >
                <Trash2 :size="14" />
              </button>
            </div>
          </div>
        </details>
      </template>
    </template>
  </section>
</template>
<style scoped>
.countdown-panel {
  text-align: left;
  display: grid;
  gap: 12px;
}
header,
footer,
.cycle-preview div,
.prepare-step,
.prepare-step label,
.countdown-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
h3 {
  font-size: 14px;
  font-weight: 550;
  overflow-wrap: anywhere;
}
summary,
small {
  font-size: 11px;
  color: var(--muted);
}
summary {
  cursor: pointer;
  padding: 6px 0;
}
details + .countdown-row {
  padding: 11px 0;
}
.countdown-panel .countdown-row {
  padding: 11px 0;
  display: grid;
  gap: 4px;
}
.countdown-main small {
  font-size: 11px;
}
.countdown-main strong {
  font-size: 14px;
}
.countdown-actions,
footer {
  justify-content: flex-end;
}
.countdown-actions {
  gap: 1px;
}
.countdown-actions button {
  width: 24px;
  height: 24px;
}
.date-form {
  display: grid;
  gap: 12px;
  font-size: 12px;
}
.date-form label:not(.check-label) {
  display: grid;
  gap: 5px;
  min-width: 0;
  color: var(--muted);
}
.pair {
  display: flex;
  align-items: center;
  gap: 12px;
}
.pair > label:not(.check-label) {
  flex: 1;
  min-width: 0;
}
.pair input {
  min-width: 0;
  max-width: 100%;
  font-size: 12px;
}
.check-label {
  white-space: nowrap;
}
.cycle-preview,
.prepare-step {
  background: var(--inset);
  padding: 10px;
  border-radius: 8px;
}
.cycle-preview div {
  margin-top: 5px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}
.past-warning,
[role="alert"] {
  color: var(--danger);
  font-size: 11px;
}
.prepare-step {
  flex-wrap: wrap;
}
.prepare-step label:not(.check-label) {
  display: flex;
  align-items: center;
  gap: 5px;
}
.prepare-step label input {
  width: 64px;
}
.prepare-step > input {
  width: 100%;
}
footer {
  padding-top: 10px;
  border-top: 1px solid var(--border);
}
</style>
