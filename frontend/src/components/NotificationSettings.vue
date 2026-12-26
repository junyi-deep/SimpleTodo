<script setup lang="ts">
import { onMounted, ref } from "vue";
import { BellRing, ShieldCheck } from "lucide-vue-next";
import { api } from "../api";
import { useTodo } from "../stores/todo";
interface Options {
  quiet: boolean;
  start: string;
  end: string;
  private: boolean;
}
const s = useTodo(),
  options = ref<Options>(),
  result = ref(""),
  busy = ref(false);
onMounted(async () => {
  try {
    options.value = await api<Options>("ReminderSettings");
  } catch (e) {
    result.value = String(e);
  }
});
async function save() {
  try {
    await api("SaveReminderSettings", options.value);
    result.value = "通知偏好已保存";
  } catch (e) {
    result.value = String(e);
  }
}
async function test() {
  busy.value = true;
  try {
    if (!s.boot?.notificationAllowed) {
      await api("Permission");
      await s.metadata();
      if (!s.boot?.notificationAllowed) {
        result.value =
          "尚未获得系统通知权限。请前往系统设置允许 SimpleTodo 发送通知。";
        return;
      }
    }
    await api("TestNotice");
    result.value =
      "已提交给系统，无法确认是否展示。如未看到，请检查系统专注模式和通知设置。";
  } catch (e) {
    result.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <section class="notification-check">
    <header>
      <strong>通知与隐私</strong
      ><button
        type="button"
        class="button"
        :disabled="busy"
        title="向系统发送一条测试通知"
        @click="test"
      >
        <BellRing :size="13" />测试通知
      </button>
    </header>
    <small
      >系统权限{{
        s.boot?.notificationAllowed ? "已开启" : "未开启"
      }}。关闭窗口后仍可提醒，退出应用后停止。<button
        type="button"
        class="text-button"
        @click="
          api('OpenNotificationSettings').catch((e) => (result = String(e)))
        "
      >
        系统通知设置
      </button></small
    >
    <template v-if="options">
      <label class="check-label"
        ><input
          type="checkbox"
          v-model="options.quiet"
          @change="save"
        />安静时段结束后汇总提醒</label
      >
      <div v-if="options.quiet" class="hours">
        <input
          aria-label="安静时段开始"
          type="time"
          v-model="options.start"
          @change="save"
        />至<input
          aria-label="安静时段结束"
          type="time"
          v-model="options.end"
          @change="save"
        />
      </div>
      <label class="check-label"
        ><input
          type="checkbox"
          v-model="options.private"
          @change="save"
        /><ShieldCheck :size="14" />隐藏通知内容</label
      >
      <small>适合锁屏和演示场景，打开后所有通知仅显示「有一项待办」。</small>
    </template>
    <p v-if="result" role="status">{{ result }}</p>
  </section>
</template>
<style scoped>
.notification-check {
  display: grid;
  gap: 9px;
  padding-block: 12px;
  border-block: 1px solid var(--border);
  font-size: 12px;
}
header,
.hours {
  display: flex;
  align-items: center;
  gap: 8px;
  justify-content: space-between;
}
.hours input {
  min-width: 0;
  flex: 1;
}
small,
p {
  font-size: 11px;
  line-height: 1.65;
  color: var(--muted);
}
</style>
