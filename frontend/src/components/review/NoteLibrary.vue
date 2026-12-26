<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import {
  Archive,
  ArrowLeft,
  ArrowUpRight,
  Check,
  ChevronLeft,
  ChevronRight,
  ClipboardList,
  Download,
  Eye,
  Files,
  History,
  LayoutTemplate,
  Maximize2,
  Minimize2,
  Pencil,
  Pin,
  Plus,
  RotateCcw,
  Save,
  Search,
  Tags,
  Trash2,
  Upload,
  X,
} from "lucide-vue-next";
import MarkdownIt from "markdown-it";
import { api, confirmAction, previewMode } from "../../api";
import type { Note } from "../../api/types";
import { useTodo } from "../../stores/todo";
import CustomSelect from "../CustomSelect.vue";
import NoteCompare from "./NoteCompare.vue";
import NoteTemplates from "./NoteTemplates.vue";
import { useNoteEditor } from "./noteEditor";
import {
  referencePattern,
  showTime,
  type NoteDocument,
  type NoteDraft,
  type NotePage,
  type NoteLink,
} from "./review";

defineProps<{ wide: boolean }>();
const emit = defineEmits<{ wide: []; task: [note: NoteLink]; change: [] }>();
const s = useTodo();
const page = ref<NotePage>({ items: [], total: 0 }),
  drafts = ref<NoteDraft[]>([]),
  versions = ref<Note[]>([]);
const search = ref(""),
  folder = ref(""),
  tag = ref(""),
  offset = ref(0),
  versionOffset = ref(0),
  draftOffset = ref(0),
  hasNextDraft = ref(false),
  panel = ref(""),
  selected = ref<string[]>([]),
  picker = ref<HTMLInputElement>();
const {
  title,
  body,
  doc,
  preview,
  busy,
  error,
  comparison,
  history,
  missing,
  links,
  dirty,
  stashed,
  linkedIds,
  start,
  clear,
  leave,
  restore,
  create: begin,
  save,
  merge,
  remove,
  convert,
  refreshLinks,
  insertReference,
} = useNoteEditor(() => {
  void refresh();
  emit("change");
});
const markdown = new MarkdownIt({ html: false, linkify: false, breaks: true });
// Preview imported Markdown without silently requesting remote images.
markdown.renderer.rules.image = (tokens, i) =>
  markdown.utils.escapeHtml(tokens[i].content || "图片");
const linkById = computed(
  () => new Map(links.value.map((l) => [l.logicalId, l])),
);
const rendered = computed(() => {
  const raw = doc.value?.content || "";
  const refs: string[] = [];
  const markup = raw.replace(referencePattern, (_, id) => {
    refs.push(id);
    return "[关联任务](#ref-" + (refs.length - 1) + ")";
  });
  const parsed = markdown.render(markup);
  return parsed.replace(/<a href="#ref-(\d+)">关联任务<\/a>/g, (_, i) => {
    const id = refs[Number(i)],
      l = linkById.value.get(id);
    return l
      ? '<button type="button" class="rv-reference" data-task="' +
          markdown.utils.escapeHtml(id) +
          '" aria-label="打开任务 ' +
          markdown.utils.escapeHtml(l.title) +
          '">' +
          markdown.utils.escapeHtml(l.title) +
          "</button>"
      : '<span class="muted">[任务已移除]</span>';
  });
});
async function follow(e: MouseEvent) {
  const target = e.target as HTMLElement;
  const id = target.closest<HTMLElement>("[data-task]")?.dataset.task;
  if (id) {
    const ref = linkById.value.get(id);
    if (ref) emit("task", ref);
    return;
  }
  const a = target.closest<HTMLAnchorElement>("a[href]");
  if (!a) return;
  e.preventDefault();
  if (!/^(https?:|mailto:)/i.test(a.getAttribute("href") || "")) {
    error.value = "仅支持 HTTP、HTTPS 和邮件链接";
    return;
  }
  if (previewMode) window.open(a.href, "_blank", "noopener,noreferrer");
  else
    try {
      await api("OpenExternal", a.href);
    } catch (e) {
      error.value = String(e);
    }
}
let seq = 0,
  openSeq = 0,
  timer = 0;
async function refresh() {
  window.clearTimeout(timer);
  const token = ++seq;
  if (doc.value) {
    void refreshLinks();
    return;
  }
  try {
    const [items, local] = await Promise.all([
      api<NotePage>("NoteList", {
        search: search.value,
        folder: folder.value,
        tag: tag.value,
        offset: offset.value,
      }),
      folder.value || search.value.trim() || tag.value
        ? []
        : api<NoteDraft[]>("NoteDrafts", draftOffset.value),
    ]);
    if (token !== seq) return;
    if (offset.value && offset.value >= items.total) {
      offset.value = 0;
      return;
    }
    if (
      !folder.value &&
      !search.value.trim() &&
      !tag.value &&
      draftOffset.value &&
      !local.length
    ) {
      draftOffset.value = Math.max(0, draftOffset.value - 10);
      return;
    }
    page.value = items;
    hasNextDraft.value = local.length > 10;
    drafts.value = local.slice(0, 10);
  } catch (e) {
    if (token === seq) error.value = String(e);
  }
}
watch([folder, tag, search], () => {
  offset.value = 0;
  draftOffset.value = 0;
});
watch([folder, tag, search, offset, draftOffset], () => {
  window.clearTimeout(timer);
  seq++;
  timer = window.setTimeout(refresh, search.value ? 150 : 0);
});
onMounted(refresh);
onBeforeUnmount(() => {
  seq++;
  window.clearTimeout(timer);
});
async function open(id: string) {
  if (doc.value?.id === id || !(await leave())) return;
  const token = ++openSeq;
  try {
    const n = await api<NoteDocument>("ReadNote", id);
    if (token !== openSeq) return;
    panel.value = "";
    await start(n, search.value.trim());
  } catch (e) {
    error.value = String(e);
  }
}
async function create(n?: { title: string; content: string }) {
  openSeq++;
  if (!(await leave())) return;
  panel.value = "";
  await begin(n);
}
async function close() {
  if (!(await leave())) return;
  clear();
  panel.value = "";
  await refresh();
}
async function discard(key: string) {
  if (!(await confirmAction("移除这份本地草稿？"))) return;
  try {
    await api("ForgetNoteDraft", key);
    await refresh();
  } catch (e) {
    error.value = String(e);
  }
}
async function recover(n: NoteDocument, purge = false) {
  if (
    purge &&
    !(await confirmAction(
      "永久删除“" + n.title + "”和全部历史版本？此操作无法撤销。",
    ))
  )
    return;
  try {
    if (purge) await api("PurgeNote", n.id, n.version);
    else await api("RecoverNote", n.id);
    await refresh();
    s.inform(purge ? "已永久移除" : "已恢复笔记");
  } catch (e) {
    error.value = String(e);
  }
}
async function historyPage(n = 0) {
  if (!doc.value?.id) return;
  try {
    versions.value = await api("NoteHistory", doc.value.id, n);
    versionOffset.value = n;
    panel.value = "history";
  } catch (e) {
    error.value = String(e);
  }
}
async function compare(v: Note) {
  if (!doc.value) return;
  try {
    const past = await api<Note>("NoteVersion", v.id, v.version);
    history.value = true;
    comparison.value = { ...doc.value, ...past };
    panel.value = "";
  } catch (e) {
    error.value = String(e);
  }
}
async function saveCopy() {
  comparison.value = undefined;
  await save(true);
}
async function importFiles() {
  if (previewMode) {
    picker.value?.click();
    return;
  }
  try {
    const count = await api<number>("ImportNoteFiles");
    if (count) {
      s.inform("已导入 " + count + " 篇笔记");
      folder.value = "";
      search.value = "";
      tag.value = "";
      await refresh();
    }
  } catch (e) {
    error.value = String(e);
  }
}
async function readFiles() {
  const input = picker.value;
  if (!input?.files?.length) return;
  try {
    if (
      input.files.length > 500 ||
      Array.from(input.files).reduce((size, f) => size + f.size, 0) >
        32 * 1024 * 1024
    )
      throw new Error("每次最多 500 篇，合计不超过 32 MiB");
    const files = await Promise.all(
      Array.from(input.files, async (f) => ({
        name: f.name,
        content: await f.text(),
      })),
    );
    const count = await api<number>("ImportMarkdown", files);
    s.inform("已导入 " + count + " 篇笔记");
    folder.value = "";
    search.value = "";
    tag.value = "";
    await refresh();
  } catch (e) {
    error.value = String(e);
  } finally {
    input.value = "";
  }
}
async function exportFiles(ids: string[]) {
  try {
    if (doc.value && dirty.value && !(await save())) return;
    if (previewMode) {
      const result = await api<{ name: string; content: string }[]>(
        "ExportMarkdown",
        ids,
      );
      for (const f of result) {
        const el = document.createElement("a");
        el.download = f.name;
        el.href = URL.createObjectURL(
          new Blob([f.content], { type: "text/markdown;charset=utf-8" }),
        );
        el.click();
        window.setTimeout(() => URL.revokeObjectURL(el.href), 2000);
      }
    } else if (!(await api<number>("ExportNoteFiles", ids))) return;
    s.inform("已导出 " + ids.length + " 篇笔记");
    selected.value = [];
    panel.value = "";
  } catch (e) {
    error.value = String(e);
  }
}
function snippet(text: string) {
  const token = search.value.trim();
  const i = text.toLowerCase().indexOf(token.toLowerCase());
  return token && i >= 0
    ? [
        text.slice(0, i),
        text.slice(i, i + token.length),
        text.slice(i + token.length),
      ]
    : [text, "", ""];
}
function togglePanel(name: string) {
  panel.value = panel.value === name ? "" : name;
}
function openLinked(id: string) {
  const l = linkById.value.get(id);
  if (l) emit("task", l);
}
function short(d: number) {
  return showTime(d).slice(2, 10);
}
defineExpose({
  leave,
  create,
  open,
  insertReference,
  hasEditor: computed(() => !!doc.value),
  refreshLinks,
  refresh,
});
</script>
<template>
  <section class="notes-pane" aria-label="复盘笔记">
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <NoteTemplates
      v-if="panel === 'templates'"
      @create="create"
      @close="panel = ''"
    />
    <template v-else-if="!doc">
      <header>
        <h2>NOTE</h2>
        <button
          v-if="wide"
          class="icon-button"
          aria-label="恢复笔记分栏"
          @click="emit('wide')"
        >
          <Minimize2 :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="导入 Markdown 笔记"
          @click="importFiles"
        >
          <Upload :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="批量导出 Markdown"
          :aria-pressed="panel === 'batch'"
          @click="
            togglePanel('batch');
            selected = [];
          "
        >
          <Download :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="笔记模板"
          @click="panel = 'templates'"
        >
          <LayoutTemplate :size="15" />
        </button>
        <button class="icon-button" aria-label="新建笔记" @click="create()">
          <Plus :size="17" />
        </button>
      </header>
      <input
        ref="picker"
        hidden
        type="file"
        multiple
        accept=".md,text/markdown"
        aria-label="选择 Markdown 文件"
        @change="readFiles"
      />
      <label class="search-control"
        ><Search :size="14" /><input
          v-model="search"
          aria-label="搜索笔记"
          placeholder="搜索标题和正文"
      /></label>
      <div class="rv-note-folders">
        <CustomSelect v-model="folder" aria-label="笔记分类">
          <option value="">{{ search ? "含归档" : "全部笔记" }}</option>
          <option value="pinned">已置顶</option>
          <option value="archive">归档</option>
          <option value="trash">回收站</option>
        </CustomSelect>
        <CustomSelect
          v-if="folder !== 'trash'"
          v-model="tag"
          searchable
          aria-label="按标签查找笔记"
        >
          <option value="">全部标签</option>
          <option v-for="item in s.tags" :key="item.id" :value="item.id">
            {{ item.name }}
          </option>
        </CustomSelect>
        <small class="muted">{{ page.total }} 篇</small>
      </div>
      <div
        v-if="panel === 'batch' && folder !== 'trash'"
        class="rv-note-action"
      >
        <button
          @click="
            selected = [
              ...new Set([...selected, ...page.items.map((n) => n.id)]),
            ]
          "
        >
          选择本页
        </button>
        <button
          class="rv-write"
          :disabled="!selected.length"
          @click="exportFiles(selected)"
        >
          导出 {{ selected.length }} 篇
        </button>
        <button
          class="icon-button"
          aria-label="取消批量导出"
          @click="
            selected = [];
            panel = '';
          "
        >
          <X :size="14" />
        </button>
      </div>
      <div v-if="drafts.length && !folder" class="rv-drafts">
        <p>
          未保存草稿
          <template v-if="draftOffset || hasNextDraft">
            <button
              class="icon-button"
              aria-label="上一页草稿"
              :disabled="!draftOffset"
              @click="draftOffset -= 10"
            >
              <ChevronLeft :size="12" />
            </button>
            {{ draftOffset / 10 + 1 }}
            <button
              class="icon-button"
              aria-label="下一页草稿"
              :disabled="!hasNextDraft"
              @click="draftOffset += 10"
            >
              <ChevronRight :size="12" />
            </button>
          </template>
        </p>
        <div v-for="d in drafts" :key="d.key" class="rv-note-line">
          <button
            class="note-item"
            @click="
              restore(d);
              panel = '';
            "
          >
            <strong>{{ d.document.title || "无标题草稿" }}</strong
            ><small>暂存 {{ showTime(d.updatedAt) }}</small>
          </button>
          <button
            class="icon-button"
            aria-label="移除本地草稿"
            @click="discard(d.key)"
          >
            <X :size="14" />
          </button>
        </div>
      </div>
      <p v-if="!page.items.length" class="muted small">
        {{
          search
            ? "没有匹配的笔记"
            : folder === "trash"
              ? "回收站为空"
              : folder || tag
                ? "这里暂无笔记"
                : "还没有笔记，记录一次思考。"
        }}
      </p>
      <div class="rv-notes-list">
        <div v-for="n in page.items" :key="n.id" class="rv-note-line">
          <input
            v-if="panel === 'batch' && folder !== 'trash'"
            v-model="selected"
            :value="n.id"
            type="checkbox"
            :aria-label="'导出 ' + n.title"
          />
          <button
            class="note-item"
            :disabled="folder === 'trash'"
            :title="n.title"
            @click="open(n.id)"
          >
            <strong
              ><Pin v-if="n.pinned" :size="12" /><Archive
                v-if="n.archived"
                :size="12"
              />{{ snippet(n.title)[0]
              }}<mark v-if="snippet(n.title)[1]">{{ snippet(n.title)[1] }}</mark
              >{{ snippet(n.title)[2] }}</strong
            >
            <small
              >创建 {{ short(n.createdAt) }} · 更新
              {{ short(n.updatedAt) }}</small
            >
            <span v-if="search && snippet(n.content)[1]" class="rv-snippet"
              >{{ snippet(n.content)[0]
              }}<mark>{{ snippet(n.content)[1] }}</mark
              >{{ snippet(n.content)[2] }}</span
            >
            <span v-if="n.tags?.length" class="rv-note-tags">{{
              s.tags
                .filter((t) => n.tags.includes(t.id))
                .map((t) => "#" + t.name)
                .join(" ")
            }}</span>
          </button>
          <template v-if="folder === 'trash'">
            <button
              class="icon-button"
              :aria-label="'恢复笔记 ' + n.title"
              @click="recover(n)"
            >
              <RotateCcw :size="14" />
            </button>
            <button
              class="icon-button"
              :aria-label="'永久删除笔记 ' + n.title"
              @click="recover(n, true)"
            >
              <Trash2 :size="14" />
            </button>
          </template>
        </div>
      </div>
      <div v-if="page.total > 40" class="rv-pages">
        <button
          class="icon-button"
          aria-label="上一页笔记"
          :disabled="!offset"
          @click="offset -= 40"
        >
          <ChevronLeft :size="14" />
        </button>
        {{ offset + 1 }} – {{ offset + page.items.length }} / {{ page.total }}
        <button
          class="icon-button"
          aria-label="下一页笔记"
          :disabled="offset + 40 >= page.total"
          @click="offset += 40"
        >
          <ChevronRight :size="14" />
        </button>
      </div>
    </template>
    <template v-else>
      <header>
        <button
          class="icon-button"
          aria-label="返回笔记列表"
          :disabled="busy"
          @click="close"
        >
          <ArrowLeft :size="16" />
        </button>
        <span class="grow">{{ doc.id ? "编辑笔记" : "新建笔记" }}</span>
        <button
          class="icon-button"
          :aria-label="wide ? '恢复笔记分栏' : '展开笔记编辑区'"
          @click="emit('wide')"
        >
          <Minimize2 v-if="wide" :size="15" /><Maximize2 v-else :size="15" />
        </button>
        <button
          v-if="doc.id"
          class="icon-button action-delete"
          aria-label="删除笔记"
          :disabled="busy"
          @click="remove"
        >
          <Trash2 :size="15" />
        </button>
        <button
          class="icon-button"
          :aria-label="preview ? '切换笔记编辑' : '切换笔记预览'"
          @click="preview = !preview"
        >
          <Pencil v-if="preview" :size="15" /><Eye v-else :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="保存笔记"
          :disabled="busy"
          @click="save()"
        >
          <Save :size="15" />
        </button>
      </header>
      <div class="rv-edit-tools">
        <button
          class="icon-button"
          aria-label="设置笔记标签"
          :aria-pressed="panel === 'tags'"
          @click="togglePanel('tags')"
        >
          <Tags :size="14" />
        </button>
        <button
          class="icon-button"
          :aria-label="doc.pinned ? '取消置顶笔记' : '置顶笔记'"
          :aria-pressed="doc.pinned"
          :disabled="busy"
          @click="doc.pinned = !doc.pinned"
        >
          <Pin :size="14" />
        </button>
        <button
          class="icon-button"
          :aria-label="doc.archived ? '取消归档笔记' : '归档笔记'"
          :aria-pressed="doc.archived"
          :disabled="busy"
          @click="doc.archived = !doc.archived"
        >
          <Archive :size="14" />
        </button>
        <button
          class="icon-button"
          aria-label="选中清单转今日任务"
          :disabled="busy || preview"
          @click="convert"
        >
          <ClipboardList :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="笔记版本历史"
          :disabled="!doc.id || busy"
          @click="panel === 'history' ? (panel = '') : historyPage()"
        >
          <History :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="导出此篇 Markdown 笔记"
          :disabled="!doc.id || busy"
          @click="exportFiles([doc.id])"
        >
          <Download :size="15" />
        </button>
        <button
          v-if="missing"
          class="icon-button"
          aria-label="另存一份笔记"
          @click="saveCopy"
        >
          <Files :size="15" />
        </button>
      </div>
      <div v-if="panel === 'tags'" class="rv-tag-list">
        <label v-for="t in s.tags" :key="t.id"
          ><input
            v-model="doc.tags"
            :value="t.id"
            :disabled="busy"
            type="checkbox"
          />{{ t.name }}</label
        >
      </div>
      <div v-if="panel === 'history'" class="rv-history">
        <p v-if="!versions.length">尚无更早版本</p>
        <button v-for="v in versions" :key="v.version" @click="compare(v)">
          {{ showTime(v.updatedAt) }} · 版本 {{ v.version }}
        </button>
        <div class="rv-pages">
          <button v-if="versionOffset" @click="historyPage(versionOffset - 30)">
            上一页
          </button>
          <button
            v-if="versions.length === 30"
            @click="historyPage(versionOffset + 30)"
          >
            下一页
          </button>
        </div>
      </div>
      <input
        ref="title"
        v-model="doc.title"
        :disabled="busy"
        class="note-title"
        aria-label="笔记标题"
        placeholder="标题（必填）"
        maxlength="200"
      />
      <article
        v-if="preview"
        class="markdown-body note-preview"
        @click="follow"
        v-html="rendered"
      />
      <textarea
        v-else
        ref="body"
        v-model="doc.content"
        :readonly="busy"
        class="note-content"
        aria-label="Markdown 笔记内容"
        placeholder="写下你的复盘，支持 Markdown。点击左侧任务的链接按钮插入引用。"
        @keydown.meta.s.prevent="save()"
        @keydown.ctrl.s.prevent="save()"
      />
      <div v-if="linkedIds.length && !preview" class="rv-linked">
        <button
          v-for="id in linkedIds"
          :key="id"
          :disabled="!linkById.has(id)"
          :aria-label="'打开关联任务 ' + (linkById.get(id)?.title || '已失效')"
          @click="openLinked(id)"
        >
          <ArrowUpRight :size="13" />{{
            linkById.get(id)?.title || "任务已移除"
          }}
        </button>
      </div>
      <small class="muted"
        >{{
          busy
            ? "保存中…"
            : stashed
              ? "草稿已暂存"
              : dirty || !doc.id
                ? "未保存"
                : "已保存"
        }}{{ doc.updatedAt ? " · " + showTime(doc.updatedAt) : "" }}</small
      >
      <NoteCompare
        v-if="comparison"
        :mine="doc"
        :other="comparison"
        :history="history"
        @copy="saveCopy"
        @close="comparison = undefined"
        @merge="merge"
      />
    </template>
  </section>
</template>
