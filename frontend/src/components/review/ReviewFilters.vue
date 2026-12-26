<script setup lang="ts">
import { computed } from "vue";
import { Search } from "lucide-vue-next";
import { useTodo } from "../../stores/todo";
import CustomSelect from "../CustomSelect.vue";
import TagFilter from "../TagFilter.vue";
import { preset, periods, type Period, type ReviewQuery } from "./review";
const props = defineProps<{
  query: ReviewQuery;
  today: string;
  home: boolean;
}>();
const emit = defineEmits<{
  change: [changes: Partial<ReviewQuery>];
  preset: [period: Period];
}>();
const s = useTodo();
const q = computed(() => props.query);
const tags = computed({
  get: () => q.value.tags,
  set: (tags: string[]) => emit("change", { tags }),
});
const names = computed(() =>
  periods.map((label) => ({ label, ...preset(label, props.today) })),
);
</script>
<template>
  <section class="rv-filter-block" aria-label="复盘范围与口径">
    <div class="rv-presets" aria-label="快速选择统计周期">
      <button
        v-for="p in names"
        :key="p.label"
        type="button"
        :aria-pressed="q.period === p.label"
        @click="emit('preset', p.label)"
      >
        {{ p.label }}
      </button>
    </div>
    <div class="review-filters rv-dates">
      <div class="rv-date-pair">
        <input
          :value="q.from"
          type="date"
          min="2000-01-01"
          max="2100-12-31"
          aria-label="统计开始日期"
          @input="
            emit('change', { from: ($event.target as HTMLInputElement).value })
          "
        />
        <span>至</span>
        <input
          :value="q.until"
          type="date"
          :min="q.from"
          max="2100-12-31"
          aria-label="统计结束日期"
          @input="
            emit('change', { until: ($event.target as HTMLInputElement).value })
          "
        />
      </div>
      <CustomSelect
        :model-value="q.basis"
        aria-label="统计日期口径"
        @update:model-value="emit('change', { basis: String($event) })"
      >
        <option value="planned">按计划日</option>
        <option value="created">按创建日</option>
        <option value="completed">按完成日</option>
      </CustomSelect>
      <CustomSelect
        :model-value="q.daily ? 'daily' : 'task'"
        aria-label="统计单位"
        :disabled="q.basis === 'created'"
        @update:model-value="emit('change', { daily: $event === 'daily' })"
      >
        <option value="task">按任务</option>
        <option value="daily">
          {{ q.basis === "completed" ? "完成次数" : "计划天次" }}
        </option>
      </CustomSelect>
      <label class="check-label"
        ><input
          :checked="q.children"
          type="checkbox"
          @change="emit('change', { children: !q.children })"
        />统计子任务</label
      >
    </div>
    <div class="report-filters rv-filters">
      <label class="search-control">
        <Search :size="14" /><input
          :value="q.search"
          placeholder="搜索任务内容"
          aria-label="搜索任务报告"
          @input="
            emit('change', {
              search: ($event.target as HTMLInputElement).value,
            })
          "
        />
      </label>
      <CustomSelect
        :model-value="q.status"
        :aria-label="home ? '统计任务状态' : '报告任务状态'"
        @update:model-value="emit('change', { status: String($event) })"
      >
        <option value="all">全部状态</option>
        <option value="pending" :disabled="q.basis === 'completed'">
          未完成
        </option>
        <option value="completed">已完成</option>
      </CustomSelect>
      <TagFilter v-model="tags" :options="s.tags" />
    </div>
  </section>
</template>
