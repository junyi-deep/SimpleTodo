<script setup lang="ts">
import { ref, computed, watch, nextTick } from "vue";
import {
  CalendarDays,
  SlidersHorizontal,
  X,
  Check,
  Bell,
  Trash2,
  BookmarkPlus,
  Tags,
  ChevronUp,
} from "lucide-vue-next";
import { api } from "../api";
import { useTodo } from "../stores/todo";
import { dayString, shiftDay } from "../api/types";
import {
  captureTokens,
  captureTitle,
  preset,
  readPreset,
  duplicateKey,
  type Token,
} from "../composables/capture";
const props = defineProps<{
  raw: string;
  date: string | null;
  child?: boolean;
  fromSelection?: boolean;
}>();
const emit = defineEmits<{ commit: []; existing: [string]; resume: [] }>();
const s = useTodo();
const today = computed(() => s.boot?.today || dayString(new Date()));
const expanded = ref(false),
  panel = ref<HTMLElement>(),
  message = ref(""),
  saving = ref(false);
const manualDate = ref<string | null>(props.date),
  manualClock = ref(""),
  manualTags = ref<string[]>([]);
const disabled = ref<string[]>([]),
  tagInput = ref(""),
  presetName = ref("");
const canParse = ref(!props.fromSelection);
const tokens = computed(() =>
  canParse.value ? captureTokens(props.raw, today.value, props.child) : [],
);
const accepted = computed(() =>
  tokens.value.filter((t) => !disabled.value.includes(t.key)),
);
const title = computed(() => captureTitle(props.raw, accepted.value));
const dayToken = computed(() => accepted.value.find((t) => t.kind === "day"));
const timeToken = computed(() => accepted.value.find((t) => t.kind === "time"));
const clock = computed(() => timeToken.value?.value || manualClock.value);
const date = computed(
  () =>
    dayToken.value?.value ||
    manualDate.value ||
    (clock.value ? today.value : null),
);
const dateLabel = computed(() =>
  date.value === today.value
    ? "今天"
    : date.value === shiftDay(today.value, 1)
      ? "明天"
      : date.value || "未排期",
);
const tags = computed(() =>
  Array.from(
    new Set([
      ...manualTags.value,
      ...accepted.value.filter((t) => t.kind === "tag").map((t) => t.value),
    ]),
  ),
);
const matches = computed(() =>
  s.tags
    .filter(
      (t) =>
        !tags.value.includes(t.name) &&
        t.name.toLowerCase().includes(tagInput.value.trim().toLowerCase()),
    )
    .slice(0, 12),
);
const reminder = computed(() =>
  date.value && clock.value
    ? new Date(date.value + "T" + clock.value).getTime()
    : undefined,
);
function warning() {
  if (clock.value && (!reminder.value || reminder.value <= Date.now()))
    return "提醒时间已过，请改期或取消提醒";
  if (
    reminder.value &&
    new Date(reminder.value).toTimeString().slice(0, 5) !== clock.value
  )
    return "本地没有这一时刻，请调整提醒";
  return "";
}
function block(token?: Token) {
  if (token && !disabled.value.includes(token.key))
    disabled.value.push(token.key);
}
function setDate(value: string | null) {
  block(dayToken.value);
  manualDate.value = value;
  if (!value) setTime("");
}
function setTime(value: string) {
  block(timeToken.value);
  manualClock.value = value;
}
function removeTag(name: string) {
  manualTags.value = manualTags.value.filter((t) => t !== name);
  block(tokens.value.find((t) => t.kind === "tag" && t.value === name));
}
function addTag(name: string) {
  const tag = name.trim().replace(/^[#＃]/, "");
  if (!tag || Array.from(tag).length > 40) return;
  const found = tokens.value.find((t) => t.kind === "tag" && t.value === tag);
  if (found) disabled.value = disabled.value.filter((k) => k !== found.key);
  else if (!manualTags.value.includes(tag)) manualTags.value.push(tag);
  tagInput.value = "";
}
function read() {
  const error = warning();
  if (error) {
    message.value = error;
    return;
  }
  return {
    title: title.value,
    date: date.value,
    fireAt: reminder.value,
    tags: tags.value,
  };
}
defineExpose({ read });
watch(tokens, (next) => {
  disabled.value = disabled.value.filter((key) =>
    next.some((t) => t.key === key),
  );
});
watch([clock, date, () => props.raw], () => (message.value = ""));
type Title = { id: string; title: string };
const other = ref<Title[]>([]);
watch(
  date,
  async (day, _, onCleanup) => {
    other.value = [];
    if (props.child) return;
    let valid = true;
    onCleanup(() => (valid = false));
    try {
      const list = await api<Title[]>("CaptureTitles", day || "");
      if (valid) other.value = list;
    } catch {
      /* Suggestions are optional when offline recovery is in progress. */
    }
  },
  { immediate: true },
);
// Build once per selected date or task snapshot. Keystrokes only normalize the draft.
const indexedTitles = computed(() => {
  const result = new Map<string, Title>();
  if (!props.child) {
    for (const t of other.value) result.set(duplicateKey(t.title), t);
    for (const t of s.snapshot.tasks) {
      if (!t.parentId && t.status !== "skipped" && t.date === date.value)
        result.set(duplicateKey(t.title), t);
    }
  }
  return result;
});
const duplicate = computed(() => {
  const key = duplicateKey(title.value);
  if (key) return indexedTitles.value.get(key);
});
type Preset = { id: string; title: string; data: string };
const presets = ref<Preset[]>([]);
async function list() {
  try {
    presets.value = await api("Collections", "capture");
  } catch (e) {
    message.value = String(e);
  }
}
async function toggle() {
  expanded.value = !expanded.value;
  if (!expanded.value) {
    emit("resume");
    return;
  }
  if (!props.child) await list();
  await nextTick();
  panel.value?.scrollIntoView({ block: "nearest" });
}
function apply(p: Preset) {
  try {
    const pref = readPreset(p.data, today.value);
    tokens.value.forEach(block);
    manualDate.value = pref.date;
    manualClock.value = pref.clock;
    manualTags.value = pref.tags;
    expanded.value = false;
    message.value = "";
    emit("resume");
  } catch (e) {
    message.value = String(e);
  }
}
async function save() {
  const name = presetName.value.trim();
  if (!name || saving.value) return;
  saving.value = true;
  try {
    await api("SaveCollection", {
      id: presets.value.find((p) => p.title === name)?.id || "",
      kind: "capture",
      title: name,
      data: JSON.stringify(
        preset(
          { date: date.value, clock: clock.value, tags: tags.value },
          today.value,
        ),
      ),
    });
    presetName.value = "";
    await list();
    message.value = "已保存录入预设";
  } catch (e) {
    message.value = String(e);
  } finally {
    saving.value = false;
  }
}
async function remove(p: Preset) {
  try {
    await api("RemoveCollection", p.id);
    await list();
  } catch (e) {
    message.value = String(e);
  }
}
</script>
<template>
  <div
    class="capture-tools"
    ref="panel"
    @mousedown="
      ($event.target as Element).closest('button') && $event.preventDefault()
    "
    @keydown.esc.stop.prevent="
      expanded = false;
      emit('resume');
    "
  >
    <div class="capture-line">
      <button
        class="where"
        :title="child ? '设置子任务标签' : '修改去向、提醒、标签和录入预设'"
        :aria-expanded="expanded"
        @click="toggle"
      >
        <CalendarDays v-if="!child" :size="12" /><Tags v-else :size="12" />{{
          child ? "跟随父任务" : dateLabel
        }}
        <ChevronUp v-if="expanded" :size="11" /><SlidersHorizontal
          v-else
          :size="11"
        />
      </button>
      <button
        v-if="dayToken"
        class="recognized"
        :aria-label="'取消日期识别 ' + dayToken.raw"
        @click="block(dayToken)"
      >
        {{ dayToken.raw }}<X :size="11" />
      </button>
      <button
        v-if="clock"
        class="recognized"
        :aria-label="'取消提醒 ' + clock"
        @click="setTime('')"
      >
        <Bell :size="11" />{{ clock }}<X :size="11" />
      </button>
      <button
        v-for="tag in tags"
        :key="tag"
        class="recognized"
        :aria-label="'取消标签 ' + tag"
        @click="removeTag(tag)"
      >
        #{{ tag }}<X :size="11" />
      </button>
      <button
        v-if="fromSelection"
        class="where"
        :aria-pressed="canParse"
        @click="canParse = !canParse"
      >
        {{ canParse ? "保留原文" : "识别日期与标签" }}
      </button>
      <button v-if="disabled.length" class="where" @click="disabled = []">
        重新识别
      </button>
    </div>
    <div v-if="duplicate" class="capture-line similar">
      <span>{{ date ? "当天" : "待整理中" }}已有同名任务</span>
      <button @click="emit('existing', duplicate.id)">打开已有</button>
      <button @click="emit('commit')">仍然新增</button>
    </div>
    <div v-if="message || warning()" class="capture-hint" role="status">
      {{ message || warning() }}
    </div>
    <div v-if="expanded" class="capture-options">
      <template v-if="!child">
        <div class="capture-line" v-if="presets.length">
          <span v-for="p of presets" :key="p.id" class="capture-preset">
            <button :title="'套用预设 ' + p.title" @click="apply(p)">
              {{ p.title }}
            </button>
            <button :aria-label="'删除预设 ' + p.title" @click="remove(p)">
              <Trash2 :size="12" />
            </button>
          </span>
        </div>
        <div class="capture-line">
          <button
            v-for="[d, label] in [
              [null, '未排期'],
              [today, '今天'],
              [shiftDay(today, 1), '明天'],
            ]"
            :key="label || ''"
            :aria-pressed="date === d"
            @click="setDate(d)"
          >
            {{ label }}
          </button>
          <input
            type="date"
            aria-label="录入日期"
            :value="date || ''"
            @change="setDate(($event.target as HTMLInputElement).value || null)"
          />
        </div>
        <div class="capture-line">
          <span>仅提醒一次</span>
          <input
            type="time"
            aria-label="录入提醒时间"
            :value="clock"
            @change="setTime(($event.target as HTMLInputElement).value)"
          />
          <button v-if="clock" aria-label="清空录入提醒" @click="setTime('')">
            <X :size="12" />
          </button>
        </div>
      </template>
      <div class="capture-line">
        <input
          type="text"
          maxlength="40"
          v-model="tagInput"
          aria-label="录入标签"
          placeholder="搜索或新增标签"
          @keydown.enter.stop.prevent="!$event.isComposing && addTag(tagInput)"
        />
        <button
          v-if="tagInput.trim()"
          aria-label="使用输入的标签"
          @click="addTag(tagInput)"
        >
          <Check :size="14" />
        </button>
        <button v-for="tag in matches" :key="tag.id" @click="addTag(tag.name)">
          #{{ tag.name }}
        </button>
      </div>
      <div v-if="!child" class="capture-line">
        <input
          v-model="presetName"
          aria-label="录入预设名称"
          maxlength="80"
          placeholder="预设名称，如生活采买"
          @keydown.enter.stop.prevent="!$event.isComposing && save()"
        />
        <button
          :disabled="!presetName.trim() || saving"
          title="仅保存日期偏移、提醒和标签，不保存标题和内容"
          @click="save"
        >
          <BookmarkPlus :size="13" />{{
            presets.some((p) => p.title === presetName.trim())
              ? "更新预设"
              : "存为预设"
          }}
        </button>
      </div>
      <button class="return" @click="toggle">
        <Check :size="13" />继续输入
      </button>
    </div>
  </div>
</template>
<style scoped>
.capture-tools {
  min-width: 0;
  font-size: 11px;
  color: var(--muted);
  line-height: 1.45;
  margin-top: 2px;
}
.capture-line,
.capture-preset,
.capture-tools button {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}
.capture-line {
  flex-wrap: wrap;
}
.capture-tools button {
  border: none;
  padding: 3px 5px;
  min-height: 22px;
  font-size: inherit;
  background: transparent;
  color: var(--muted);
  border-radius: 5px;
  overflow-wrap: anywhere;
  max-width: 100%;
  text-align: left;
}
.capture-tools button:hover,
.capture-tools button:focus-visible,
.capture-tools button[aria-pressed="true"],
.capture-preset {
  background: var(--surface);
  color: var(--text);
}
.capture-tools button svg {
  flex: none;
}
.capture-tools .where {
  padding-inline: 3px 5px;
}
.capture-tools .recognized,
.similar button,
.capture-tools button.return {
  background: var(--surface);
  color: var(--text);
}
.capture-hint,
.similar {
  margin-top: 4px;
}
.capture-options {
  display: grid;
  gap: 6px;
  border-top: 1px solid var(--border);
  margin-top: 6px;
  padding: 7px 0 2px;
}
.capture-options input {
  font: inherit;
  height: 27px;
  min-height: 0;
  min-width: 0;
  max-width: 100%;
  padding: 0 6px;
  background: var(--surface);
  color: var(--text);
  border-radius: 5px;
}
.capture-options input[type="text"] {
  flex: 1 1 105px;
}
.capture-tools button.return {
  justify-self: end;
}
.capture-preset {
  border-radius: 5px;
  max-width: 100%;
}
.capture-preset button:last-child {
  flex: none;
}
</style>
