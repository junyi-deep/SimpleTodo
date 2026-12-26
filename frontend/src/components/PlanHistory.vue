<script setup lang="ts">
import { ref, watch, computed } from "vue";
import { History } from "lucide-vue-next";
import { type Task } from "../api/types";
import { api } from "../api";
import { keyOf, dateOf, stamp, delta } from "../composables/calendar";
interface Change {
  kind: string;
  old: number | null;
  end: number | null;
  when: number;
}
const props = defineProps<{ task: Task }>();
const changes = ref<Change[]>([]),
  error = ref("");
const extensions = computed(() =>
  changes.value.filter((c) => c.kind === "auto"),
);
const initial = computed(
  () =>
    changes.value.filter((c) => c.kind !== "day").at(-1)?.old ??
    props.task.plannedEnd,
);
const current = computed(
  () => props.task.extendedUntil || props.task.plannedEnd,
);
const duration = computed(() =>
  extensions.value.reduce(
    (sum, c) =>
      sum +
      (c.end && c.old ? Math.max(0, delta(dateOf(c.end), dateOf(c.old))) : 0),
    0,
  ),
);
const label = (n?: number | null) => (n ? dateOf(n) : "持续");
let seq = 0;
watch(
  () => props.task.id,
  async () => {
    const n = ++seq;
    try {
      const list = await api<Change[]>("PlanHistory", keyOf(props.task));
      if (n === seq) changes.value = list;
    } catch (e) {
      error.value = String(e);
    }
  },
  { immediate: true },
);
</script>
<template>
  <details
    v-if="changes.length || task.extendedUntil || error"
    class="plan-history"
  >
    <summary aria-label="查看排期变更记录">
      <History :size="13" /> 排期记录
      <span
        >{{ changes.length }} 次变更{{
          duration ? " · 自动延长 " + duration + " 天" : ""
        }}</span
      >
    </summary>
    <p>原截止 {{ label(initial) }} · 当前截止 {{ label(current) }}</p>
    <ul>
      <li v-for="(change, i) in changes" :key="i">
        <span>{{
          change.kind === "auto"
            ? "自动延期"
            : change.kind === "day"
              ? "单日移动"
              : "手动改期"
        }}</span>
        {{ label(change.old) }} → {{ label(change.end) }}
        <small>{{ stamp(change.when) }}</small>
      </li>
    </ul>
    <p v-if="error" class="error">{{ error }}</p>
  </details>
</template>
<style scoped>
.plan-history {
  color: var(--muted);
  font-size: 11px;
  padding: 8px 0;
}
.plan-history summary,
.plan-history li {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}
.plan-history summary {
  cursor: pointer;
}
.plan-history summary span,
.plan-history li small {
  margin-left: auto;
}
.plan-history ul {
  margin: 0;
  padding: 0;
  max-height: 152px;
  overflow: auto;
}
.plan-history li {
  border-top: 1px solid var(--border-subtle);
  padding: 7px 0;
}
.plan-history p {
  color: var(--text);
  margin-block: 8px;
}
</style>
