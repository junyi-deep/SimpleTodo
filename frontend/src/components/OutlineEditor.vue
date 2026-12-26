<script setup lang="ts">
import { computed } from "vue";
import { IndentDecrease, IndentIncrease } from "lucide-vue-next";
import { selectedLines, type OutlineLine } from "../composables/outline";
const props = defineProps<{ maxDepth: number }>();
const lines = defineModel<OutlineLine[]>({ required: true });
const included = computed(() => selectedLines(lines.value));
function normalize() {
  let next = 0;
  for (const line of lines.value)
    if (line.checked) {
      line.depth = Math.min(line.depth, next, props.maxDepth);
      next = line.depth + 1;
    }
}
function canIndent(i: number) {
  const line = lines.value[i];
  if (!line.checked || line.depth >= props.maxDepth) return false;
  for (let j = i - 1; j >= 0; j--)
    if (lines.value[j].checked) return line.depth <= lines.value[j].depth;
  return false;
}
function shift(i: number, offset: number) {
  const old = lines.value[i].depth;
  for (let j = i; j < lines.value.length; j++) {
    const line = lines.value[j];
    if (j !== i && line.depth <= old) break;
    line.depth = Math.min(props.maxDepth, line.depth + offset);
  }
  normalize();
}
</script>
<template>
  <section class="outline-editor" aria-label="调整清单">
    <header>
      <strong>选中 {{ included.length }} / {{ lines.length }} 行</strong
      ><span>已跳过空行、清理序号</span>
    </header>
    <div class="outline-rows">
      <div
        class="outline-line"
        v-for="(line, i) of lines"
        :key="i"
        :class="{ omit: !line.checked }"
        :style="{ paddingLeft: line.depth * 14 + 6 + 'px' }"
      >
        <label
          ><input
            v-model="line.checked"
            type="checkbox"
            @change="normalize"
          /><span>{{ line.title }}</span></label
        >
        <button
          class="icon-button"
          :aria-label="'第 ' + (i + 1) + ' 行向上提一级'"
          :disabled="!line.checked || line.depth < 1"
          @click="shift(i, -1)"
        >
          <IndentDecrease :size="14" />
        </button>
        <button
          class="icon-button"
          :aria-label="'第 ' + (i + 1) + ' 行向下缩一级'"
          :disabled="!canIndent(i)"
          @click="shift(i, 1)"
        >
          <IndentIncrease :size="14" />
        </button>
      </div>
    </div>
  </section>
</template>
<style scoped>
.outline-editor {
  border: 1px solid var(--border);
  border-radius: 8px;
  overflow: hidden;
}
header,
.outline-line,
.outline-line label {
  display: flex;
  align-items: center;
  gap: 6px;
}
header {
  justify-content: space-between;
  background: var(--secondary);
  font-size: 11px;
  padding: 6px 9px;
  color: var(--muted);
}
.outline-rows {
  max-height: min(32vh, 260px);
  overflow: auto;
  overscroll-behavior: contain;
}
.outline-line {
  min-height: 30px;
  padding: 1px 5px;
  font-size: 12px;
  gap: 2px;
}
.outline-line:hover {
  background: var(--hover);
}
.outline-line label {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.omit span {
  text-decoration: line-through;
  color: var(--muted);
}
</style>
