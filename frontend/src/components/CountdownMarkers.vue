<script setup lang="ts">
import { computed } from "vue";
import { Flag } from "lucide-vue-next";
import { useTodo } from "../stores/todo";
import { isOccurrence, openTimeItem } from "../composables/timeTools";
const props = defineProps<{ day: string }>(),
  s = useTodo();
const markers = computed(
  () => s.boot?.countdowns.filter((c) => isOccurrence(c, props.day)) || [],
);
</script>
<template>
  <button
    v-for="c in markers"
    :key="c.id"
    type="button"
    class="date-marker"
    :aria-label="'打开倒计时 ' + c.name"
    :title="'打开倒计时 ' + c.name"
    @pointerdown.stop
    @click.stop="openTimeItem('countdown', c.id)"
  >
    <Flag :size="11" /><span>{{ c.name }}</span>
  </button>
</template>
<style scoped>
.date-marker {
  display: flex;
  align-items: center;
  gap: 3px;
  width: 100%;
  min-width: 0;
  padding: 3px 4px;
  color: var(--action-reminder);
  background: color-mix(in srgb, currentColor 8%, transparent);
  border-radius: 4px;
  font-size: 11px;
}
.date-marker:hover {
  background: color-mix(in srgb, currentColor 16%, transparent);
}
.date-marker span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.date-marker svg {
  flex: none;
}
</style>
