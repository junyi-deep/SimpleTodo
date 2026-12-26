<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, watch, nextTick } from "vue";
import { Search, X, CornerDownLeft } from "lucide-vue-next";
const emit = defineEmits<{ jump: [tab: string, key: string] }>();
const options = [
  ["general", "startup", "登录时启动", "开机 自动运行 登录启动 托盘"],
  ["general", "postpone", "自动延期", "自动顺延 逾期 未完成"],
  ["general", "done", "完成项置底", "已完成 排序"],
  ["general", "entry", "Tab 连续录入", "子任务 编辑"],
  ["general", "sound", "提醒声音", "静音 音效"],
  ["general", "focus", "默认专注分钟数", "时长 番茄钟 计时"],
  [
    "general",
    "notifications",
    "系统通知与隐私",
    "测试通知 安静时段 通知权限 免打扰 锁屏 演示",
  ],
  ["appearance", "theme", "主题", "夜间 浅色 深色 暗色 跟随系统"],
  ["appearance", "type", "正文字号", "字体 大小 缩放"],
  ["appearance", "density", "清单间距", "行距 密度 宽松 紧凑"],
  ["appearance", "motion", "动态效果", "动效 动画 减少动态"],
  ["appearance", "stars", "打字星光", "星星 输入 粒子"],
  ["appearance", "level", "显示层级", "置顶 置底 桌面模式 固定"],
  ["appearance", "opacity", "背景不透明度", "透明度 透明 窗口"],
  ["appearance", "gather", "窗口位置", "多屏 显示器 收拢 布局 恢复窗口"],
  ["keys", "shortcuts", "全局快捷键", "快捷键录制 摘录 选中文字 快速新增"],
  ["keys", "guide", "应用内操作", "键盘 快捷键 帮助"],
  ["data", "calendar", "本机日历", "Outlook 会议 空档 工作时间 同步"],
  ["data", "directory", "数据目录", "迁移 文件夹 存储"],
  ["data", "backups", "完整数据库备份", "还原 恢复 备份"],
  ["data", "days", "节假日", "调休 假期"],
  ["tags", "tags", "标签管理", "颜色 分类 排序 标签"],
  ["about", "version", "版本与更新", "升级 安装包 检查更新 关于"],
  ["about", "proxy", "更新代理", "网络 HTTP 用户名 密码"],
] as const;
const search = ref(""),
  index = ref(0),
  host = ref<HTMLElement>(),
  input = ref<HTMLInputElement>();
const hits = computed(() =>
  options.filter(([, , name, alias]) =>
    (name + alias).toLowerCase().includes(search.value.trim().toLowerCase()),
  ),
);
watch(search, () => (index.value = 0));
function jump(i: number) {
  const item = hits.value[i];
  if (!item) return;
  search.value = "";
  emit("jump", item[0], item[1]);
}
function keyboard(e: KeyboardEvent) {
  if (e.isComposing) return;
  if (e.key === "Escape" && search.value) {
    e.stopPropagation();
    e.preventDefault();
    search.value = "";
    return;
  }
  if (!search.value) return;
  if (e.key === "Enter") {
    e.stopPropagation();
    e.preventDefault();
    jump(index.value);
    return;
  }
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.stopPropagation();
    e.preventDefault();
    index.value =
      (index.value + (e.key === "ArrowDown" ? 1 : -1) + hits.value.length) %
      Math.max(1, hits.value.length);
    void nextTick(() =>
      host.value
        ?.querySelector("[aria-selected=true]")
        ?.scrollIntoView({ block: "nearest" }),
    );
  }
}
function outside(e: PointerEvent) {
  if (!host.value?.contains(e.target as Node)) search.value = "";
}
function shortcut(e: KeyboardEvent) {
  if (
    (e.metaKey || e.ctrlKey) &&
    e.key.toLowerCase() === "f" &&
    !e.shiftKey &&
    !e.defaultPrevented
  ) {
    e.preventDefault();
    input.value?.focus();
    input.value?.select();
  }
}
onMounted(() => {
  window.addEventListener("pointerdown", outside);
  window.addEventListener("keydown", shortcut);
});
onUnmounted(() => {
  window.removeEventListener("pointerdown", outside);
  window.removeEventListener("keydown", shortcut);
});
</script>
<template>
  <div ref="host" class="setting-search" @keydown="keyboard">
    <Search :size="13" aria-hidden="true" />
    <input
      ref="input"
      v-model="search"
      placeholder="搜索设置"
      aria-label="搜索设置"
      role="combobox"
      aria-autocomplete="list"
      :aria-expanded="!!search"
      aria-controls="preference-hits"
      :aria-activedescendant="
        search && hits[index] ? 'preference-' + hits[index][1] : undefined
      "
    />
    <button
      v-if="search"
      class="icon-button"
      aria-label="清空设置搜索"
      @click="
        search = '';
        input?.focus();
      "
    >
      <X :size="12" />
    </button>
    <div
      v-if="search"
      id="preference-hits"
      class="setting-hits"
      role="listbox"
      aria-label="匹配的设置"
    >
      <button
        v-for="([, key, name], i) in hits"
        :key="key"
        :id="'preference-' + key"
        role="option"
        :aria-selected="index === i"
        :title="'定位到' + name"
        @pointermove="index = i"
        @click="jump(i)"
      >
        {{ name }}<CornerDownLeft v-if="index === i" :size="12" />
      </button>
      <p v-if="!hits.length">没有匹配的设置</p>
    </div>
  </div>
</template>
<style scoped>
.setting-search {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
  background: var(--inset);
  border: 1px solid var(--border);
  border-radius: 7px;
  margin-left: auto;
  padding-inline: 9px 3px;
  width: min(215px, 43vw);
  height: 29px;
  color: var(--muted);
  font-size: 12px;
  font-weight: 400;
}
.setting-search:focus-within {
  border-color: var(--focus);
}
.settings-dialog .setting-search input {
  flex: 1;
  min-width: 0;
  width: auto;
  border: none !important;
  box-shadow: none !important;
  border-radius: 0;
  background: transparent;
  padding: 0;
  font-size: 12px;
}
.setting-search .icon-button {
  height: 22px;
  width: 22px;
}
.setting-hits {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  z-index: 15;
  background: var(--surface);
  box-shadow: var(--shadow-popover);
  padding: 5px;
  width: min(245px, 80vw);
  border: 1px solid var(--border);
  border-radius: 9px;
  max-height: 45vh;
  overflow: auto;
}
.setting-hits button,
.setting-hits p {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 8px;
  color: var(--text);
  font-size: 12px;
  text-align: left;
  border-radius: 5px;
}
.setting-hits button[aria-selected="true"] {
  background: var(--secondary);
}
</style>
