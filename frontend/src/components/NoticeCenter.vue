<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from "vue";
import {
  Check,
  CheckCheck,
  Clock3,
  X,
  ArrowUpRight,
  Bell,
} from "lucide-vue-next";
import { api, confirmAction } from "../api";
import { type Notice, dayString, shiftDay } from "../api/types";
import { useTodo } from "../stores/todo";
import { localMinute } from "../composables/taskTime";
import { stamp } from "../composables/timeTools";
const emit = defineEmits<{
  close: [];
  open: [id: string, type: string, edit: boolean];
}>();
const props = defineProps<{ incoming?: Notice }>();
const s = useTodo(),
  upcoming = ref(false),
  timers = ref<Notice[]>([]),
  active = ref(""),
  custom = ref(""),
  panel = ref<HTMLElement>(),
  busy = ref(false),
  result = ref("");
const labels: Record<string, string> = {
  missed: "错过",
  uncertain: "发送状态未知",
  expired: "已过期",
  failed: "发送失败",
  quiet: "安静时段",
  submitted: "已提交",
};
const sources: Record<string, string> = {
  task: "任务",
  countdown: "倒计时",
  focus: "专注",
};
const records = computed(() => {
  if (upcoming.value) return timers.value;
  const list = s.boot?.notices || [];
  return props.incoming && !list.some((n) => n.id === props.incoming?.id)
    ? [props.incoming, ...list]
    : list;
});
async function refresh() {
  try {
    await s.metadata();
    timers.value = await api<Notice[]>("NoticeTimeline");
  } catch (e) {
    result.value = String(e);
  }
}
function outside(e: PointerEvent) {
  if (
    !panel.value?.contains(e.target as Node) &&
    !(e.target as HTMLElement).closest("dialog,.tools")
  )
    emit("close");
}
onMounted(() => {
  document.addEventListener("pointerdown", outside);
  void refresh();
  panel.value?.querySelector("button")?.focus();
});
onUnmounted(() => document.removeEventListener("pointerdown", outside));
async function act(n: Notice, action: string, at = 0) {
  if (busy.value) return;
  if (action === "snooze" && (!Number.isFinite(at) || at <= Date.now())) {
    result.value = "请选择未来的提醒时间";
    return;
  }
  busy.value = true;
  result.value = "";
  try {
    await api("NoticeAction", n.id, action, at);
    active.value = "";
    await refresh();
    if (n.id === props.incoming?.id) {
      emit("close");
      s.inform(action === "snooze" ? "已延后本次提醒" : "已处理");
    } else
      result.value = action === "snooze" ? "下次提醒 " + stamp(at) : "已处理";
  } catch (e) {
    result.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function clear() {
  if (await confirmAction("将全部错过的提醒标为已处理？")) {
    await s.run(() => api("DismissNotices"));
    await refresh();
  }
}
const tomorrow = () =>
  new Date(shiftDay(dayString(new Date()), 1) + "T09:00").getTime();
function select(n: Notice) {
  active.value = active.value === n.id ? "" : n.id;
  custom.value = localMinute(Date.now() + 30 * 60000);
}
</script>
<template>
  <section
    ref="panel"
    v-motion:popover
    class="notice-panel notice-center"
    role="dialog"
    aria-label="提醒中心"
    @keydown.esc.stop.prevent="emit('close')"
  >
    <header>
      <strong><Bell :size="14" />提醒中心</strong
      ><button
        class="icon-button"
        aria-label="关闭提醒记录"
        @click="emit('close')"
      >
        <X :size="14" />
      </button>
    </header>
    <nav class="segmented">
      <button :class="{ active: !upcoming }" @click="upcoming = false">
        待处理 {{ s.boot?.notices.length || 0 }}</button
      ><button :class="{ active: upcoming }" @click="upcoming = true">
        未来七天
      </button>
    </nav>
    <p v-if="result" role="status">{{ result }}</p>
    <p v-if="!records.length" class="muted">
      {{ upcoming ? "未来七天没有提醒。" : "没有错过的提醒。" }}
    </p>
    <article v-for="n in records" :key="n.id">
      <button
        class="notice-link"
        :title="upcoming ? '编辑提醒来源' : '定位提醒来源'"
        @click="emit('open', n.sourceId, n.sourceType, upcoming)"
      >
        <span>{{ n.title }}</span
        ><ArrowUpRight :size="13" />
      </button>
      <small
        >{{ sources[n.sourceType] }} · {{ stamp(n.fireAt) }}
        {{ labels[n.state] }}</small
      >
      <footer v-if="!upcoming">
        <button
          class="button"
          title="只处理这条记录"
          :disabled="busy"
          @click="act(n, 'dismiss')"
        >
          <Check :size="12" />已处理
        </button>
        <button class="button" title="仅延后本次提醒" @click="select(n)">
          <Clock3 :size="12" />稍后
        </button>
        <button
          class="button"
          v-if="n.sourceType === 'task'"
          title="勾选原任务及其步骤"
          :disabled="busy"
          @click="act(n, 'complete')"
        >
          <CheckCheck :size="12" />完成任务
        </button>
      </footer>
      <section v-if="active === n.id" class="snooze">
        <button class="button" @click="act(n, 'snooze', Date.now() + 600000)">
          10 分钟
        </button>
        <button class="button" @click="act(n, 'snooze', Date.now() + 3600000)">
          1 小时
        </button>
        <button class="button" @click="act(n, 'snooze', tomorrow())">
          明早 9 点
        </button>
        <input
          type="datetime-local"
          v-model="custom"
          aria-label="自选延后时间"
        />
        <button
          class="button"
          @click="act(n, 'snooze', new Date(custom).getTime())"
        >
          延后
        </button>
      </section>
    </article>
    <button
      v-if="!upcoming && s.boot?.notices.length"
      class="text-button"
      @click="clear"
    >
      全部标为已处理
    </button>
  </section>
</template>
<style scoped>
.notice-center.notice-panel {
  position: fixed;
  top: 48px;
  right: 8px;
  z-index: 80;
  display: block;
  width: min(342px, calc(100vw - 16px));
  margin: 0;
  max-height: calc(100dvh - 60px);
  overflow: auto;
  background: var(--surface);
  font-size: 12px;
  box-shadow: var(--shadow-popover);
  padding: 12px;
}
.notice-center header,
.notice-center strong,
.notice-link,
footer,
.snooze {
  display: flex;
  align-items: center;
  gap: 6px;
}
.notice-center header,
.notice-link {
  justify-content: space-between;
}
.notice-center nav {
  margin: 8px 0;
  padding: 3px;
}
.notice-center article {
  border-bottom: 1px solid var(--border);
  padding: 10px 0;
}
.notice-link {
  font-size: 13px;
  text-align: left;
  width: 100%;
  overflow-wrap: anywhere;
}
.notice-link svg {
  flex: none;
}
.notice-center small,
.notice-center p {
  font-size: 11px;
  margin: 5px 0;
  color: var(--muted);
}
.snooze,
footer {
  flex-wrap: wrap;
}
.snooze {
  padding-top: 6px;
}
.snooze input {
  font-size: 11px;
  flex: 1;
  min-width: 0;
}
.notice-center .button {
  font-size: 11px;
  min-height: 26px;
  padding: 4px 7px;
}
.notice-center .text-button {
  margin-top: 10px;
}
</style>
