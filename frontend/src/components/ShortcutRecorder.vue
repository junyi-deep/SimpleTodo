<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Keyboard, RotateCcw, Delete, Check } from "lucide-vue-next";
import { api, previewMode } from "../api";
import { useTodo } from "../stores/todo";
const s = useTodo();
const labels = {
  main: "显示 / 隐藏主窗口",
  quick: "快速新增任务",
  selection: "摘录选中文字",
};
type Action = keyof typeof labels;
const actions = Object.keys(labels) as Action[];
const setting = (key: Action) =>
  "shortcut" + key.charAt(0).toUpperCase() + key.slice(1);
const mac = computed(
  () =>
    s.boot?.capabilities.platform === "darwin" ||
    navigator.platform.includes("Mac"),
);
const current = (key: Action) => s.boot?.settings[setting(key)] || "";
const staged = ref<Record<Action, string>>({
    main: "",
    quick: "",
    selection: "",
  }),
  recording = ref<Action>(),
  busy = ref(false);
const warning = ref(""),
  feedback = ref("");
watch(
  () => s.boot?.settings,
  () => {
    for (const k of actions)
      if (recording.value !== k) staged.value[k] = current(k);
  },
  { immediate: true },
);
const normalized = (value: string) =>
  value
    .replace("CmdOrCtrl", mac.value ? "Cmd" : "Ctrl")
    .toUpperCase()
    .split("+")
    .sort()
    .join("+");
function conflict(key: Action, value: string) {
  if (!value) return "";
  const match = actions.find(
    (k) => k !== key && normalized(current(k)) === normalized(value),
  );
  if (match) return "与「" + labels[match] + "」冲突，原绑定保留";
  const appKeys = [
    "CmdOrCtrl+N",
    "CmdOrCtrl+T",
    "CmdOrCtrl+F",
    "CmdOrCtrl+K",
    "CmdOrCtrl+C",
    "CmdOrCtrl+V",
    "CmdOrCtrl+X",
    "CmdOrCtrl+Z",
    "CmdOrCtrl+Shift+F",
    "CmdOrCtrl+Q",
  ];
  if (appKeys.some((k) => normalized(k) === normalized(value)))
    return "与常用应用快捷键冲突，请换一个组合";
  return "";
}
function record(e: KeyboardEvent, key: Action) {
  if (e.key === "Tab") {
    recording.value = undefined;
    return;
  }
  e.preventDefault();
  e.stopPropagation();
  if (e.isComposing || e.repeat) return;
  recording.value = key;
  warning.value = "";
  feedback.value = "";
  if (e.key === "Escape") {
    staged.value[key] = current(key);
    recording.value = undefined;
    return;
  }
  if (e.key === "Backspace" || e.key === "Delete") {
    staged.value[key] = "";
    return;
  }
  if (["Meta", "Control", "Alt", "Shift"].includes(e.key)) return;
  const base = e.code.replace(/^(Key|Digit)/, "");
  if (
    !/^(?:[A-Z0-9]|F(?:[1-9]|1[0-9]|2[0-4])|Space)$/.test(base) ||
    (!e.metaKey && !e.altKey && !e.ctrlKey)
  ) {
    warning.value = "请使用 Ctrl、⌘ 或 Alt 搭配字母、数字、空格或功能键";
    return;
  }
  const mods = [
    e.metaKey ? (mac.value ? "CmdOrCtrl" : "Super") : "",
    e.ctrlKey ? "Ctrl" : "",
    e.altKey ? "Alt" : "",
    e.shiftKey ? "Shift" : "",
  ].filter(Boolean);
  staged.value[key] = [...mods, base].join("+");
  warning.value = conflict(key, staged.value[key]);
}
async function apply(key: Action, value = staged.value[key]) {
  if (busy.value) return;
  warning.value = conflict(key, value);
  feedback.value = "";
  if (warning.value) return;
  busy.value = true;
  try {
    if (previewMode) await api("Settings", { [setting(key)]: value });
    else await api("Shortcut", key, value);
    recording.value = undefined;
    await s.metadata();
    feedback.value = labels[key] + (value ? "已保存" : "已清空");
  } catch (e) {
    warning.value = String(e);
    staged.value[key] = current(key);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <section class="shortcut-list">
    <p>点击录制框后按下组合键，再点勾号保存。Esc 取消，默认不绑定。</p>
    <article v-for="key in actions" :key="key">
      <header>
        <span>{{ labels[key] }}</span
        ><small>当前 {{ current(key) || "未绑定" }}</small>
      </header>
      <div class="capture-field">
        <button
          class="recorder"
          :aria-label="'录制' + labels[key]"
          :title="'录制' + labels[key]"
          :class="{ listening: recording === key }"
          @click="recording = key"
          @keydown="record($event, key)"
        >
          <Keyboard :size="15" />{{
            staged[key] || (recording === key ? "请按组合键" : "点击录制")
          }}
        </button>
        <button
          class="icon-button"
          :aria-label="'保存' + labels[key]"
          :disabled="busy"
          @click="apply(key)"
        >
          <Check :size="15" />
        </button>
        <button
          class="icon-button"
          :aria-label="'清空' + labels[key]"
          :disabled="busy"
          @click="apply(key, '')"
        >
          <Delete :size="15" />
        </button>
        <button
          class="icon-button"
          :aria-label="labels[key] + '恢复默认（未绑定）'"
          :disabled="busy"
          @click="apply(key, '')"
        >
          <RotateCcw :size="14" />
        </button>
      </div>
    </article>
    <p role="alert" v-if="warning">{{ warning }}</p>
    <p role="status" v-if="feedback">{{ feedback }}</p>
    <p>
      摘录仅在按下快捷键时读取其他应用的选区及可用的网页链接。macOS
      需授予辅助功能权限，部分应用不提供选区。
    </p>
  </section>
</template>
<style scoped>
.shortcut-list {
  display: grid;
  gap: 12px;
  text-align: left;
}
.shortcut-list p,
.shortcut-list small {
  font-size: 11px;
  line-height: 1.55;
  color: var(--muted);
}
.shortcut-list header,
.capture-field,
.recorder {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}
.shortcut-list header {
  justify-content: space-between;
  margin-bottom: 6px;
  flex-wrap: wrap;
}
.recorder {
  flex: 1;
  min-width: 0;
  background: var(--inset);
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 8px 10px;
  font-size: 12px;
  overflow-wrap: anywhere;
  text-align: left;
}
.recorder svg {
  flex: none;
  color: var(--icon);
}
.recorder.listening {
  border-color: var(--focus);
  background: var(--surface);
}
.shortcut-list p[role="alert"] {
  color: var(--danger);
}
</style>
