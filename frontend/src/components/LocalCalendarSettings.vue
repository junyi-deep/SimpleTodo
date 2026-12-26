<script setup lang="ts">
import { ref, onMounted } from "vue";
import { RotateCcw } from "lucide-vue-next";
import { api } from "../api";
import { useTodo } from "../stores/todo";
import { shiftDay, type LocalCalendarSource } from "../api/types";
import {
  type CalendarState,
  type Hours,
  clock,
  minute,
  stamp,
  dateOf,
} from "../composables/calendar";
const s = useTodo(),
  state = ref<CalendarState>({ sources: [], lastSync: 0, events: [] }),
  sources = ref<LocalCalendarSource[]>([]),
  selected = ref<string[]>([]),
  privacy = ref<Record<string, boolean>>({}),
  busy = ref(false),
  error = ref(""),
  loaded = ref(false),
  hours = ref<Hours>();
const from = () => s.boot?.today || s.date;
const args = (): [string, string] => [from(), shiftDay(from(), 42)];
async function guard(fn: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await fn();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
function update(v: CalendarState) {
  state.value = v;
  selected.value = v.sources.slice();
  privacy.value = Object.fromEntries(
    (v.details || []).map((d) => [d.id, d.busyOnly]),
  );
}
onMounted(() =>
  guard(async () => {
    update(await api("LocalCalendarState", ...args()));
    hours.value = await api("CalendarHours");
  }),
);
function discover() {
  return guard(async () => {
    sources.value = await api("LocalCalendarSources");
    loaded.value = true;
  });
}
function notify() {
  document.dispatchEvent(new Event("todo:local-calendar-changed"));
  if (typeof BroadcastChannel !== "undefined") {
    const channel = new BroadcastChannel("simpletodo-calendar");
    channel.postMessage("sources");
    channel.close();
  }
}
function save(ids: string[]) {
  return guard(async () => {
    const before = new Map(
      (state.value.details || []).map((d) => [d.id, d.busyOnly]),
    );
    // Apply a privacy switch before the very first read for a newly selected source.
    for (const id of ids)
      if (!!privacy.value[id] !== !!before.get(id))
        await api("CalendarPrivacy", id, !!privacy.value[id]);
    update(await api("ConfigureLocalCalendar", ids, ...args()));
    loaded.value = false;
    notify();
    s.inform(
      !ids.length
        ? "已停止显示本机日历"
        : state.value.details?.some((d) => d.error)
          ? "部分来源需要重试"
          : "本机日历已启用，只读显示日程",
    );
  });
}
function retry(id: string) {
  return guard(async () => {
    update(await api("RetryCalendar", id, ...args()));
    notify();
  });
}
function saveHours() {
  return guard(async () => {
    if (
      !hours.value ||
      Object.values(hours.value).some((n) => !Number.isFinite(n))
    )
      throw new Error("请检查工作时间与午休");
    await api("SaveCalendarHours", hours.value);
    notify();
    s.inform("可用时间已更新");
  });
}
</script>
<template>
  <section class="local-calendar-settings" aria-label="本机 Outlook 日程">
    <h3>本机 Outlook 日程</h3>
    <p class="muted small">只读显示本机日程，不修改原日程，也不会上传待办。</p>
    <p v-if="s.boot?.capabilities.platform === 'darwin'" class="muted small">
      请先在 macOS 系统设置中启用 Outlook / Exchange 日历，并允许日历访问。仅在
      Outlook 应用内的日历无法读取。
    </p>
    <p v-else class="muted small">
      需要已配置账户的经典 Outlook。新版 Outlook 不支持本地日历接口。
    </p>
    <div class="inline-actions">
      <button class="button" :disabled="busy" @click="discover">
        {{ busy ? "读取中…" : "选择本机日历" }}
      </button>
      <button
        v-if="state.sources.length"
        class="button"
        :disabled="busy"
        @click="save([])"
      >
        停止显示
      </button>
    </div>
    <div v-if="loaded" class="local-calendar-choices">
      <p v-if="!sources.length" class="muted small">
        未找到本机日历，请检查系统账户和日历访问权限。
      </p>
      <div v-for="src in sources" :key="src.id" class="source">
        <label
          ><input
            v-model="selected"
            type="checkbox"
            :value="src.id"
            :disabled="busy"
          />{{ src.name }}<small class="muted">{{ src.source }}</small></label
        >
        <label v-if="selected.includes(src.id)"
          ><input
            v-model="privacy[src.id]"
            type="checkbox"
            :disabled="busy"
          />仅保留忙闲</label
        >
      </div>
      <small v-if="sources.length" class="muted"
        >启用仅保留忙闲后，保存即清除该来源缓存中的标题和地点。</small
      >
      <button
        v-if="sources.length"
        class="button primary"
        :disabled="busy"
        @click="save(selected)"
      >
        保存并读取日程
      </button>
    </div>
    <div class="source state" v-for="src in state.details" :key="src.id">
      <div>
        <strong>{{ src.name || "本机日历" }}</strong> {{ src.source }}
        {{ src.busyOnly ? " · 仅忙闲" : "" }}
        <p class="muted">
          {{ src.lastSync ? "上次读取 " + stamp(src.lastSync) : "尚未读取"
          }}<span v-if="src.from">
            · 覆盖 {{ dateOf(src.from) }} 至 {{ dateOf(src.until - 1) }}</span
          >
        </p>
        <p v-if="src.error" class="error">
          {{ src.error }}{{ src.lastSync ? " · 仍使用缓存" : "" }}
        </p>
      </div>
      <button
        class="icon-button"
        :aria-label="'重试读取 ' + src.name"
        :disabled="busy"
        @click="retry(src.id)"
      >
        <RotateCcw :size="13" />
      </button>
    </div>
    <details v-if="hours">
      <summary>工作时段与会议留白</summary>
      <div class="work">
        <label
          v-for="pair in [
            ['start', '开始工作'],
            ['end', '结束工作'],
            ['lunchStart', '午休开始'],
            ['lunchEnd', '午休结束'],
          ] as const"
          :key="pair[0]"
          class="field"
          ><span>{{ pair[1] }}</span
          ><input
            type="time"
            :value="clock(hours[pair[0]])"
            @change="
              hours[pair[0]] = minute(($event.target as HTMLInputElement).value)
            "
        /></label>
        <label class="field"
          ><span>会前留白（分钟）</span
          ><input type="number" min="0" max="240" v-model.number="hours.before"
        /></label>
        <label class="field"
          ><span>会后留白（分钟）</span
          ><input type="number" min="0" max="240" v-model.number="hours.after"
        /></label>
      </div>
      <p class="muted small">
        午休起止时间相同可取消午休。留白仅影响空闲时段。
      </p>
      <button class="button" :disabled="busy" @click="saveHours">
        保存工作时段
      </button>
    </details>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
  </section>
</template>
<style scoped>
.source {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
  overflow-wrap: anywhere;
}
.source label:last-child {
  flex-shrink: 0;
}
.state {
  border-bottom: 1px solid var(--border-subtle);
  padding: 9px 0;
}
.state p {
  font-size: 11px;
  margin: 2px 0;
}
.work {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px 10px;
}
.field {
  min-width: 0;
}
.field input {
  width: 100%;
  min-width: 0;
}
summary {
  cursor: pointer;
  font-size: 13px;
  font-weight: 500;
  padding: 12px 0;
}
.local-calendar-settings p {
  margin-bottom: 8px;
}
</style>
