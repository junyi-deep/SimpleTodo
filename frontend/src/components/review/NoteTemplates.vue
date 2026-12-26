<script setup lang="ts">
import { onMounted, ref } from "vue";
import { Pencil, Plus, Trash2, X } from "lucide-vue-next";
import { api, confirmAction } from "../../api";
import { dayString } from "../../api/types";
import type { NoteTemplate } from "./review";
const emit = defineEmits<{
  close: [];
  create: [note: { title: string; content: string }];
}>();
const items = ref<NoteTemplate[]>([]),
  editing = ref<NoteTemplate>(),
  error = ref("");
async function load() {
  try {
    items.value = await api("NoteTemplates");
  } catch (e) {
    error.value = String(e);
  }
}
onMounted(load);
async function set(t: NoteTemplate, remove = false) {
  if (
    remove &&
    !(await confirmAction("删除模板“" + t.name + "”？已有笔记会保留。"))
  )
    return;
  try {
    await api("SetNoteTemplate", t, remove);
    editing.value = undefined;
    error.value = "";
    await load();
  } catch (e) {
    error.value = String(e);
  }
}
function use(t: NoteTemplate) {
  const date = dayString(new Date());
  emit("create", {
    title: t.title.replaceAll("{{日期}}", date),
    content: t.content.replaceAll("{{日期}}", date),
  });
}
</script>
<template>
  <section class="rv-templates">
    <header>
      <h2>笔记模板</h2>
      <button
        v-if="!editing"
        class="icon-button"
        aria-label="新建自定义模板"
        @click="editing = { id: '', name: '', title: '', content: '' }"
      >
        <Plus :size="14" />
      </button>
      <button
        class="icon-button"
        aria-label="关闭笔记模板"
        @click="emit('close')"
      >
        <X :size="14" />
      </button>
    </header>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <template v-if="editing">
      <input
        v-model="editing.name"
        aria-label="模板名称"
        placeholder="模板名称"
        maxlength="40"
      />
      <input
        v-model="editing.title"
        aria-label="模板标题"
        placeholder="笔记标题"
        maxlength="200"
      />
      <small v-pre>标题或正文中可用 {{ 日期 }} 插入当天日期。</small>
      <textarea
        v-model="editing.content"
        aria-label="模板正文"
        placeholder="Markdown 模板正文"
      />
      <div>
        <button @click="editing = undefined">取消</button
        ><button class="rv-write" @click="set(editing)">保存模板</button>
      </div>
    </template>
    <template v-else>
      <div v-for="item in items" :key="item.id">
        <button class="grow text-left" @click="use(item)">
          {{ item.name }}
        </button>
        <button
          class="icon-button"
          :aria-label="'编辑模板 ' + item.name"
          @click="editing = { ...item }"
        >
          <Pencil :size="14" />
        </button>
        <button
          class="icon-button"
          :aria-label="'删除模板 ' + item.name"
          @click="set(item, true)"
        >
          <Trash2 :size="14" />
        </button>
      </div>
    </template>
  </section>
</template>
<style scoped>
.rv-templates {
  display: grid;
  align-content: start;
  gap: 10px;
  font-size: 12px;
}
.rv-templates header,
.rv-templates > div {
  display: flex;
  align-items: center;
  gap: 6px;
}
.rv-templates h2 {
  margin: 0;
  flex: 1;
}
.rv-templates > div {
  border-bottom: 1px solid var(--border-subtle);
  padding: 4px 0;
  justify-content: space-between;
}
.rv-templates textarea {
  height: 200px;
}
.rv-templates input,
.rv-templates textarea {
  min-width: 0;
  width: 100%;
}
</style>
