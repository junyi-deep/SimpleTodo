<script setup lang="ts">
import { computed, onMounted, ref, nextTick } from "vue";
import {
  Paperclip,
  Image,
  Download,
  Trash2,
  Undo2,
  X,
  FileText,
} from "lucide-vue-next";
import { api, previewMode } from "../api";

type Entry = {
  id: string;
  name: string;
  mediaType: string;
  size: number;
  source?: File;
};
type FileData = { name: string; content: string };
const props = defineProps<{ logicalId: string }>();
const entries = ref<Entry[]>([]),
  removed = ref<string[]>([]),
  picker = ref<HTMLInputElement>(),
  error = ref(""),
  viewer = ref<HTMLDialogElement>(),
  image = ref(""),
  imageName = ref(""),
  drag = ref(false);
const names = new Map<string, string>();
const added = computed(() => entries.value.filter((f) => f.source));
const renamed = computed(() =>
  entries.value.filter(
    (f) =>
      !f.source && !removed.value.includes(f.id) && names.get(f.id) !== f.name,
  ),
);
const dirty = computed(
  () => !!(added.value.length || removed.value.length || renamed.value.length),
);
const isImage = (f: Entry) =>
  /^image\/(png|jpeg|webp|gif|bmp)$/.test(f.mediaType);
const sizeLabel = (n: number) =>
  n >= 1048576 ? (n / 1048576).toFixed(1) + " MB" : Math.ceil(n / 1024) + " KB";
onMounted(async () => {
  try {
    const list = await api<Entry[]>("TaskFiles", props.logicalId);
    for (const f of list) names.set(f.id, f.name);
    entries.value = [...list, ...added.value];
  } catch (e) {
    error.value = String(e);
  }
});
function add(files: FileList | null) {
  if (!files?.length) return;
  error.value = "";
  let total = added.value.reduce((n, f) => n + f.size, 0);
  for (const file of Array.from(files)) {
    if (
      file.size === 0 ||
      total + file.size > 16 * 1024 * 1024 ||
      entries.value.length - removed.value.length >= 64
    ) {
      error.value =
        "已跳过空文件或超出限制的文件。每次保存可添加 16 MB，每项任务最多 64 个附件。";
      continue;
    }
    total += file.size;
    entries.value.push({
      id: crypto.randomUUID(),
      name: file.name || "截图.png",
      mediaType: file.type,
      size: file.size,
      source: file,
    });
  }
  if (picker.value) picker.value.value = "";
}
function paste(e: ClipboardEvent) {
  if (e.clipboardData?.files.length) {
    e.preventDefault();
    add(e.clipboardData.files);
  }
}
function drop(e: DragEvent) {
  drag.value = false;
  if (e.dataTransfer?.files.length) {
    e.preventDefault();
    e.stopPropagation();
    add(e.dataTransfer.files);
  }
}
function toggle(f: Entry) {
  if (f.source) entries.value = entries.value.filter((x) => x.id !== f.id);
  else if (removed.value.includes(f.id))
    removed.value = removed.value.filter((id) => id !== f.id);
  else removed.value.push(f.id);
}
function encode(f: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",")[1]);
    reader.onerror = () => reject(Error("附件读取失败"));
    reader.readAsDataURL(f);
  });
}
async function preview(f: Entry) {
  try {
    const content = f.source
      ? await encode(f.source)
      : (await api<FileData>("ReadTaskFile", props.logicalId, f.id)).content;
    image.value = "data:" + f.mediaType + ";base64," + content;
    imageName.value = f.name;
    await nextTick();
    viewer.value?.showModal();
  } catch (e) {
    error.value = String(e);
  }
}
async function download(f: Entry) {
  try {
    if (!previewMode) {
      await api("SaveTaskFile", props.logicalId, f.id);
      return;
    }
    const data = await api<FileData>("ReadTaskFile", props.logicalId, f.id);
    const link = document.createElement("a");
    link.href = "data:application/octet-stream;base64," + data.content;
    link.download = f.name;
    link.click();
  } catch (e) {
    error.value = String(e);
  }
}
async function changes() {
  return {
    remove: removed.value,
    rename: renamed.value.map((f) => ({ id: f.id, name: f.name })),
    add: await Promise.all(
      added.value.map(async (f) => ({
        name: f.name,
        content: await encode(f.source!),
      })),
    ),
  };
}
async function compareFiles() {
  const current = await api<Entry[]>("TaskFiles", props.logicalId);
  const incoming = new Map(current.map((f) => [f.id, f.name]));
  const conflicts: {
    label: string;
    original: string;
    local: string;
    remote: string;
    apply: () => void;
  }[] = [];
  for (const f of entries.value) {
    if (f.source) continue;
    const original = names.get(f.id);
    const remote = incoming.get(f.id);
    if (original === undefined || remote === original) continue;
    const local = removed.value.includes(f.id) ? "移除附件" : f.name;
    conflicts.push({
      label: "附件 " + original,
      original,
      local,
      remote: remote ?? "已移除",
      apply: () => {
        removed.value = removed.value.filter((id) => id !== f.id);
        if (remote === undefined) {
          entries.value = entries.value.filter((entry) => entry.id !== f.id);
          names.delete(f.id);
        } else {
          names.set(f.id, remote);
          f.name = remote;
        }
      },
    });
  }
  return conflicts;
}
defineExpose({ dirty, changes, paste, drop, compareFiles });
</script>
<template>
  <section
    class="file-shelf"
    :class="{ drag }"
    aria-label="任务附件"
    @dragover.prevent="drag = true"
    @dragleave="drag = false"
    @drop="drop"
  >
    <input
      ref="picker"
      hidden
      type="file"
      multiple
      aria-label="选择附件"
      @change="add(picker?.files || null)"
    />
    <button
      class="attach"
      type="button"
      aria-label="添加附件"
      title="添加本地文件，也可直接粘贴截图"
      @click="picker?.click()"
    >
      <Paperclip :size="14" />添加附件
    </button>
    <span class="hint">拖入文件或粘贴截图</span>
    <div
      class="file-row"
      v-for="f in entries"
      :key="f.id"
      :class="{ removed: removed.includes(f.id) }"
    >
      <button
        v-if="isImage(f)"
        class="icon-button"
        :aria-label="'预览 ' + f.name"
        @click="preview(f)"
      >
        <Image :size="15" />
      </button>
      <FileText v-else :size="14" />
      <input
        v-model="f.name"
        :aria-label="'重命名附件 ' + (names.get(f.id) || f.source?.name)"
        :disabled="removed.includes(f.id)"
        maxlength="200"
      />
      <small>{{ removed.includes(f.id) ? "待移除" : sizeLabel(f.size) }}</small>
      <button
        v-if="!f.source && !removed.includes(f.id)"
        class="icon-button"
        :aria-label="'另存为 ' + f.name"
        @click="download(f)"
      >
        <Download :size="14" />
      </button>
      <button
        class="icon-button"
        :aria-label="
          (removed.includes(f.id) ? '撤销移除 ' : '移除附件 ') + f.name
        "
        @click="toggle(f)"
      >
        <Undo2 v-if="removed.includes(f.id)" :size="14" /><Trash2
          v-else
          :size="14"
        />
      </button>
    </div>
    <p v-if="dirty" class="hint">保存任务后生效 · 附件随完整数据库备份保留</p>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <dialog
      v-if="image"
      ref="viewer"
      aria-label="预览图片"
      @keydown.esc.stop
      @cancel.stop
      @close="image = ''"
    >
      <header class="dialog-header">
        <strong>{{ imageName }}</strong
        ><button
          class="icon-button"
          aria-label="关闭预览"
          @click="viewer?.close()"
        >
          <X :size="15" />
        </button>
      </header>
      <img v-if="image" :src="image" :alt="imageName" />
    </dialog>
  </section>
</template>
<style scoped>
.file-shelf {
  padding-block: 5px 10px;
  border-bottom: 1px solid var(--border-subtle);
  margin-bottom: 12px;
  min-width: 0;
}
.file-shelf.drag {
  background: var(--accent-soft);
  border-radius: 6px;
}
.file-shelf input[hidden] {
  display: none;
}
.attach {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-weight: 500;
  font-size: 12px;
  padding: 4px 6px;
  border-radius: 5px;
  margin-right: 8px;
}
.attach:hover {
  background: var(--hover);
}
.hint,
.file-row small {
  font-size: 11px;
  color: var(--muted);
}
.file-row {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 3px 2px;
  min-width: 0;
}
.file-row input {
  min-width: 0;
  flex: 1;
  padding: 3px 5px;
  font-size: 12px;
  background: var(--inset);
  border: 1px solid transparent;
  border-radius: 5px;
}
.file-row input:focus {
  border-color: var(--border-strong);
}
.file-row.removed input {
  text-decoration: line-through;
}
.file-shelf dialog {
  width: fit-content;
  max-width: 94vw;
  max-height: 92vh;
}
.file-shelf dialog strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.file-shelf img {
  display: block;
  max-width: 92vw;
  max-height: 76vh;
  object-fit: contain;
}
</style>
