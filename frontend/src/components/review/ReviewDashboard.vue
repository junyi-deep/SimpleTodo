<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ChevronLeft, ChevronRight, ArrowUpRight } from "lucide-vue-next";
import { parseDay, shiftDay } from "../../api/types";
import { useTodo } from "../../stores/todo";
import {
  duration,
  indicatorNames,
  type ReviewResult,
  type ReviewQuery,
} from "./review";
const props = defineProps<{ report: ReviewResult; query: ReviewQuery }>();
const emit = defineEmits<{ drill: [kind: string, value: string] }>();
const s = useTodo();
const r = computed(() => props.report);
const count = (key: string) => r.value.indicators[key] || 0;
const percent = (a: number, b: number) =>
  b ? Math.round((a / b) * 100) + "%" : "—";
const slices = computed(() => {
  const rate = r.value.done / (r.value.total || 1);
  const x = 60 + Math.sin(2 * Math.PI * rate) * 56;
  const y = 60 - Math.cos(2 * Math.PI * rate) * 56;
  return [
    {
      id: "completed",
      n: r.value.done,
      d: `M60 60 L60 4 A56 56 0 ${rate > 0.5 ? 1 : 0} 1 ${x} ${y} Z`,
    },
    {
      id: "pending",
      n: r.value.total - r.value.done,
      d: `M60 60 L${x} ${y} A56 56 0 ${rate < 0.5 ? 1 : 0} 1 60 4 Z`,
    },
  ];
});
const tags = computed(() =>
  s.tags
    .map((t) => ({ ...t, n: r.value.tags[t.id] || 0 }))
    .filter((t) => t.n)
    .sort((a, b) => b.n - a.n),
);
const flows = computed(() => {
  const { current: c, previous: p } = r.value;
  return [
    { name: "新增", now: c.added, prior: p.added },
    { name: "完成", now: c.finished, prior: p.finished },
    { name: "净积压", now: c.added - c.finished, prior: p.added - p.finished },
  ];
});
const year = ref("");
watch(
  () => [r.value.current.from, r.value.current.until],
  () => {
    year.value = r.value.current.until.slice(0, 4);
  },
  { immediate: true },
);
const heatDays = computed(() => {
  const days: string[] = [];
  const { from, until } = r.value.current;
  const end = until < year.value + "-12-31" ? until : year.value + "-12-31";
  const start = from > year.value + "-01-01" ? from : year.value + "-01-01";
  for (let day = start; day <= end && days.length < 366; day = shiftDay(day, 1))
    days.push(day);
  return days;
});
const pad = computed(() => (parseDay(heatDays.value[0]).getDay() + 6) % 7);
const trend = computed(() =>
  Array.from({ length: 14 }, (_, i) =>
    shiftDay(r.value.current.until, i - 13),
  ).filter((d) => d >= r.value.current.from),
);
const trendMax = computed(() =>
  Math.max(1, ...trend.value.map((d) => r.value.days[d] || 0)),
);
const heatKey = (d: string) => d + " 完成 " + (r.value.days[d] || 0) + " 项";
const drillDay = (d: string) => {
  if (r.value.days[d]) emit("drill", "day", d);
};
function moveCell(e: KeyboardEvent, i: number) {
  const delta = (
    { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 } as Record<
      string,
      number
    >
  )[e.key];
  if (!delta) return;
  e.preventDefault();
  const row = (e.currentTarget as HTMLElement).parentElement;
  row?.querySelectorAll("button")[i + delta]?.focus();
}
const timing = computed(() => [
  { name: "预计", value: duration(r.value.minutes * 60) },
  { name: "净专注", value: duration(r.value.seconds) },
  {
    name: "差值",
    value: r.value.minutes
      ? (r.value.seconds > r.value.minutes * 60 ? "+" : "") +
        duration(r.value.seconds - r.value.minutes * 60)
      : "—",
  },
]);
</script>
<template>
  <div class="rv-dashboard">
    <div class="rv-row">
      <section>
        <h2>
          任务分布 <span>{{ query.daily ? "按天次" : "按任务" }}</span>
        </h2>
        <div class="rv-pie-line">
          <svg
            class="review-pie"
            viewBox="0 0 120 120"
            role="img"
            :aria-label="`任务完成状态饼图：共 ${r.total} 项，已完成 ${r.done} 项，未完成 ${r.total - r.done} 项`"
          >
            <circle v-if="!r.total" class="pie-empty" cx="60" cy="60" r="56" />
            <template v-for="slice in slices" :key="slice.id">
              <circle
                v-if="slice.n && slice.n === r.total"
                :class="'pie-' + slice.id"
                :data-tip="
                  '查看' +
                  indicatorNames[slice.id] +
                  '任务，共 ' +
                  slice.n +
                  ' 项'
                "
                cx="60"
                cy="60"
                r="56"
                @click="emit('drill', 'indicator', slice.id)"
              />
              <path
                v-else-if="slice.n"
                :d="slice.d"
                :class="'pie-' + slice.id"
                :data-tip="
                  '查看' +
                  indicatorNames[slice.id] +
                  '任务，共 ' +
                  slice.n +
                  ' 项'
                "
                @click="emit('drill', 'indicator', slice.id)"
              />
            </template>
            <circle
              cx="60"
              cy="60"
              r="39"
              fill="var(--surface)"
              pointer-events="none"
            />
            <text
              x="60"
              y="66"
              text-anchor="middle"
              font-size="20"
              font-weight="600"
              fill="currentColor"
              pointer-events="none"
            >
              {{ percent(r.done, r.total) }}
            </text>
          </svg>
          <div class="rv-legend">
            <button data-tip="查看全部任务" @click="emit('drill', '', '')">
              全部<strong>{{ r.total }}</strong>
            </button>
            <button
              v-for="slice in slices"
              :key="slice.id"
              :data-tip="
                '查看' +
                indicatorNames[slice.id] +
                '任务，共 ' +
                slice.n +
                ' 项'
              "
              @click="emit('drill', 'indicator', slice.id)"
            >
              <i :class="'pie-' + slice.id" />{{ indicatorNames[slice.id]
              }}<strong>{{ slice.n }}</strong>
            </button>
          </div>
        </div>
      </section>
      <section>
        <h2>准时率 <span>以原截止时间为准</span></h2>
        <div class="rv-punctual">
          <strong>{{
            percent(count("onTime"), count("onTime") + count("late"))
          }}</strong>
          <span class="rv-track"
            ><i
              :style="{
                width:
                  percent(count('onTime'), count('onTime') + count('late')) ===
                  '—'
                    ? '0%'
                    : percent(count('onTime'), count('onTime') + count('late')),
              }"
          /></span>
        </div>
        <div class="rv-trio">
          <button
            v-for="key in ['onTime', 'late', 'open']"
            :key="key"
            @click="emit('drill', 'indicator', key)"
          >
            {{ indicatorNames[key] }}<strong>{{ count(key) }}</strong>
          </button>
        </div>
      </section>
      <section>
        <h2>
          与上期比较
          <span
            >{{ r.previous.from.slice(5) }} —
            {{ r.previous.until.slice(5) }}</span
          >
        </h2>
        <div class="rv-flow">
          <div v-for="item in flows" :key="item.name">
            <span>{{ item.name }}</span
            ><strong>{{ item.now }}</strong
            ><small :class="{ positive: item.now > item.prior }">{{
              item.now === item.prior
                ? "持平"
                : (item.now > item.prior ? "+" : "") + (item.now - item.prior)
            }}</small>
          </div>
        </div>
      </section>
    </div>
    <section class="rv-heat">
      <h2><span class="rv-title">完成热力图</span></h2>
      <div class="rv-heat-key">
        <template
          v-if="r.current.from.slice(0, 4) !== r.current.until.slice(0, 4)"
        >
          <button
            class="icon-button"
            aria-label="查看上一年热力图"
            :disabled="year === r.current.from.slice(0, 4)"
            @click="year = String(Number(year) - 1)"
          >
            <ChevronLeft :size="13" /></button
          >{{ year }}
          <button
            class="icon-button"
            aria-label="查看下一年热力图"
            :disabled="year === r.current.until.slice(0, 4)"
            @click="year = String(Number(year) + 1)"
          >
            <ChevronRight :size="13" />
          </button>
        </template>
        按实际完成日 <span>少</span
        ><i v-for="n in 5" :key="n" :data-level="n - 1" />多
      </div>
      <div v-if="heatDays.length <= 42" class="rv-short-heat">
        <button
          v-for="day in heatDays"
          :key="day"
          :aria-label="heatKey(day)"
          :title="heatKey(day)"
          :aria-disabled="!r.days[day]"
          @click="drillDay(day)"
        >
          <i :data-level="Math.min(r.days[day] || 0, 4)" />
          <span>{{ day.slice(5) }}</span>
          <strong>{{ r.days[day] || 0 }}</strong>
        </button>
      </div>
      <div v-else class="rv-heat-scroll">
        <div
          class="rv-heat-grid"
          :style="{ '--weeks': Math.ceil((heatDays.length + pad) / 7) }"
        >
          <i v-for="n in pad" :key="n" />
          <button
            v-for="(day, i) in heatDays"
            :key="day"
            :data-level="Math.min(r.days[day] || 0, 4)"
            :aria-label="heatKey(day)"
            :title="heatKey(day)"
            :tabindex="i === 0 ? 0 : -1"
            :aria-disabled="!r.days[day]"
            @click="drillDay(day)"
            @keydown="moveCell($event, i)"
          />
        </div>
      </div>
      <div v-if="heatDays.length > 42" class="rv-boundaries">
        <span>{{ heatDays[0] }}</span
        ><span>{{ heatDays[heatDays.length - 1] }}</span>
      </div>
    </section>
    <div class="rv-row rv-lower">
      <section>
        <h2>积压时长 <span>从创建日算起</span></h2>
        <div class="rv-trio">
          <button
            v-for="key in ['fresh', 'week', 'old']"
            :key="key"
            @click="emit('drill', 'indicator', key)"
          >
            {{ indicatorNames[key] }}<strong>{{ count(key) }}</strong>
          </button>
        </div>
        <div class="rv-legend rv-alerts">
          <button
            v-for="key in ['stale', 'delayed']"
            :key="key"
            :aria-label="'查看' + indicatorNames[key]"
            @click="emit('drill', 'indicator', key)"
          >
            {{ indicatorNames[key] }}<strong>{{ count(key) }}</strong
            ><ArrowUpRight :size="13" />
          </button>
        </div>
      </section>
      <section>
        <h2>投入与估时</h2>
        <div class="rv-trio">
          <p v-for="item in timing" :key="item.name">
            {{ item.name }}<strong>{{ item.value }}</strong>
          </p>
        </div>
        <h2>最近两周</h2>
        <div role="img" aria-label="最近两周完成任务柱状图" class="rv-trend">
          <button
            v-for="d in trend"
            :key="d"
            :aria-label="heatKey(d)"
            :title="heatKey(d)"
            :aria-disabled="!r.days[d]"
            @click="drillDay(d)"
          >
            <i
              :style="{
                height: Math.max(2, (38 * (r.days[d] || 0)) / trendMax) + 'px',
              }"
            /><span>{{ d.slice(-2) }}</span>
          </button>
        </div>
      </section>
      <section>
        <h2>标签分布</h2>
        <p v-if="!tags.length" class="muted small">所选任务还没有标签。</p>
        <div class="rv-tag-stats">
          <button
            v-for="tag in tags"
            :key="tag.id"
            :data-tip="
              '查看带有「' + tag.name + '」的任务，共 ' + tag.n + ' 项'
            "
            @click="emit('drill', 'tag', tag.id)"
          >
            <span>{{ tag.name }}</span
            ><span class="rv-track"
              ><i
                :style="{
                  width: percent(tag.n, r.total),
                  background: tag.color,
                }" /></span
            ><strong>{{ tag.n }}</strong>
          </button>
        </div>
      </section>
    </div>
  </div>
</template>
