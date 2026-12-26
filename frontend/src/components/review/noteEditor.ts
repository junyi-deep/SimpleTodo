import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { api, confirmAction, previewMode } from "../../api";
import { registerEditorGuard } from "../../composables/editorGuard";
import { useTodo } from "../../stores/todo";
import {
  emptyDocument,
  referencePattern,
  selectedLines,
  type NoteDocument,
  type NoteDraft,
  type NoteLink,
} from "./review";
import type { Note } from "../../api/types";

export function useNoteEditor(changed: () => void) {
  const s = useTodo();
  const title = ref<HTMLInputElement>(),
    body = ref<HTMLTextAreaElement>();
  const doc = ref<NoteDocument>(),
    original = ref<NoteDocument>(),
    draftKey = ref("");
  const savedDraft = ref(""),
    preview = ref(false),
    busy = ref(false),
    error = ref("");
  const comparison = ref<NoteDocument>(),
    history = ref(false),
    missing = ref(false);
  const links = ref<NoteLink[]>([]);
  const json = computed(() => JSON.stringify(doc.value));
  const dirty = computed(
    () => !!doc.value && json.value !== JSON.stringify(original.value),
  );
  const stashed = computed(
    () => dirty.value && savedDraft.value === json.value,
  );
  let timer = 0,
    queue = Promise.resolve(),
    linkRev = 0;
  function stash() {
    window.clearTimeout(timer);
    if (!doc.value || busy.value) return queue;
    const text = json.value,
      key = draftKey.value,
      keep = dirty.value;
    queue = queue
      .then(async () => {
        if (keep) await api("KeepNoteDraft", key, JSON.parse(text));
        else await api("ForgetNoteDraft", key);
        if (draftKey.value === key) savedDraft.value = keep ? text : "";
      })
      .catch((e) => {
        error.value = "草稿暂存失败 · " + String(e);
      });
    return queue;
  }
  watch(
    json,
    () => {
      window.clearTimeout(timer);
      if (doc.value && !busy.value && (dirty.value || savedDraft.value))
        timer = window.setTimeout(stash, 360);
    },
    { flush: "sync" },
  );
  async function leave() {
    if (busy.value) return false;
    if (!dirty.value) {
      window.clearTimeout(timer);
      await queue;
      if (savedDraft.value) await stash();
      return true;
    }
    if (!(await confirmAction("放弃未保存的笔记？本地草稿也会移除。")))
      return false;
    window.clearTimeout(timer);
    await queue;
    try {
      await api("ForgetNoteDraft", draftKey.value);
      original.value = undefined;
      doc.value = undefined;
      savedDraft.value = "";
      return true;
    } catch (e) {
      error.value = String(e);
      return false;
    }
  }
  const release = registerEditorGuard(() => dirty.value, leave);
  const flush = () => {
    if (dirty.value) void stash();
  };
  const hidden = () => {
    if (document.hidden) flush();
  };
  window.addEventListener("pagehide", flush);
  document.addEventListener("visibilitychange", hidden);
  onBeforeUnmount(() => {
    flush();
    window.removeEventListener("pagehide", flush);
    document.removeEventListener("visibilitychange", hidden);
    release();
  });
  function clear() {
    window.clearTimeout(timer);
    doc.value = undefined;
    original.value = undefined;
    error.value = "";
    preview.value = false;
    comparison.value = undefined;
    missing.value = false;
    links.value = [];
    savedDraft.value = "";
  }
  function accept(n: NoteDocument) {
    original.value = structuredClone(n);
    doc.value = n;
    savedDraft.value = "";
    error.value = "";
    missing.value = false;
    comparison.value = undefined;
    void refreshLinks();
  }
  async function start(n: NoteDocument, term = "") {
    clear();
    draftKey.value = crypto.randomUUID();
    accept(n);
    await nextTick();
    const index = n.content.toLowerCase().indexOf(term.toLowerCase());
    if (term && index >= 0 && body.value) {
      const field = body.value;
      field.focus();
      field.setSelectionRange(index, index + term.length);
      const mirror = document.createElement("textarea");
      const style = getComputedStyle(field);
      mirror.style.cssText = `position:fixed;visibility:hidden;pointer-events:none;width:${field.offsetWidth}px;height:0;font:${style.font};padding:${style.padding};line-height:${style.lineHeight};box-sizing:border-box`;
      mirror.value = n.content.slice(0, index);
      document.body.appendChild(mirror);
      field.scrollTop = Math.max(
        0,
        mirror.scrollHeight - field.clientHeight / 2,
      );
      mirror.remove();
    } else {
      title.value?.focus();
      if (term) {
        const i = n.title.toLowerCase().indexOf(term.toLowerCase());
        if (i >= 0) title.value?.setSelectionRange(i, i + term.length);
      }
    }
  }
  async function restore(item: NoteDraft) {
    if (busy.value) return;
    busy.value = true;
    try {
      const d = await api<NoteDraft>("ReadNoteDraft", item.key);
      clear();
      draftKey.value = d.key;
      original.value = emptyDocument();
      if (d.document.id) {
        try {
          original.value = await api<NoteDocument>("ReadNote", d.document.id);
        } catch {
          missing.value = true;
        }
      }
      doc.value = d.document;
      savedDraft.value = json.value;
      await refreshLinks();
    } catch (e) {
      error.value = String(e);
      changed();
    } finally {
      busy.value = false;
    }
  }
  async function create(n?: { title: string; content: string }) {
    await start(emptyDocument());
    if (n && doc.value) {
      Object.assign(doc.value, { title: n.title, content: n.content });
      await stash();
      body.value?.focus();
    }
  }
  async function save(copy = false) {
    if (!doc.value || busy.value) return false;
    if (!doc.value.title.trim()) {
      error.value = "笔记标题必填";
      title.value?.focus();
      return false;
    }
    busy.value = true;
    window.clearTimeout(timer);
    await queue;
    try {
      let input = doc.value;
      if (copy) {
        const note = doc.value;
        const available = await api<{ id: string }[]>("Tags").catch(
          () => s.tags,
        );
        input = {
          ...note,
          id: "",
          version: 0,
          tags: note.tags.filter((id) => available.some((t) => t.id === id)),
          title: [...note.title].slice(0, 195).join("") + " · 副本",
        };
      }
      const n = await api<NoteDocument>("SaveDocument", input, draftKey.value);
      accept(n);
      s.inform("笔记已保存");
      changed();
      return true;
    } catch (e) {
      error.value = String(e);
      if (error.value.includes("CONFLICT") && doc.value.id) {
        history.value = false;
        try {
          comparison.value = await api("ReadNote", doc.value.id);
        } catch {
          missing.value = true;
        }
      }
      return false;
    } finally {
      busy.value = false;
      if (dirty.value) void stash();
    }
  }
  function merge(value: { title: string; content: string }) {
    if (!comparison.value || !doc.value) return;
    const mine = doc.value;
    const base = original.value;
    const source = history.value ? mine : comparison.value;
    const remoteTags = new Set(source.tags);
    if (!history.value) {
      for (const id of base?.tags || [])
        if (!mine.tags.includes(id)) remoteTags.delete(id);
      for (const id of mine.tags)
        if (!base?.tags.includes(id) && s.tags.some((t) => t.id === id))
          remoteTags.add(id);
      original.value = source;
    }
    doc.value = {
      ...source,
      ...value,
      tags: [...remoteTags],
      pinned: mine.pinned !== base?.pinned ? mine.pinned : source.pinned,
      archived:
        mine.archived !== base?.archived ? mine.archived : source.archived,
    };
    comparison.value = undefined;
    preview.value = false;
    error.value = "";
  }
  async function remove() {
    if (
      !doc.value?.id ||
      busy.value ||
      !(await confirmAction(
        "将笔记“" + doc.value.title + "”移到回收站？未保存的修改会被丢弃。",
      ))
    )
      return false;
    busy.value = true;
    window.clearTimeout(timer);
    await queue;
    try {
      await api("DeleteNote", doc.value.id, doc.value.version);
      await api("ForgetNoteDraft", draftKey.value);
      clear();
      changed();
      s.inform("笔记已移到回收站");
      return true;
    } catch (e) {
      error.value = String(e);
      return false;
    } finally {
      busy.value = false;
      if (dirty.value) void stash();
    }
  }
  async function convert() {
    const field = body.value;
    if (!field || !doc.value || busy.value) return;
    if (field.selectionStart === field.selectionEnd) {
      error.value = "请先选中 Markdown 清单行";
      return;
    }
    const { first, last } = selectedLines(
      field.value,
      field.selectionStart,
      field.selectionEnd,
    );
    if (
      !(await confirmAction(
        `保存笔记，并将第 ${first + 1}–${last + 1} 行清单转为今日待办？保留缩进层级，原文会附上引用。`,
      ))
    )
      return;
    if ((dirty.value || !doc.value.id) && !(await save())) return;
    busy.value = true;
    try {
      const n = await api<NoteDocument>(
        "ConvertNoteList",
        doc.value.id,
        doc.value.version,
        first,
        last,
      );
      accept(n);
      changed();
      s.inform("已添加到今日计划");
    } catch (e) {
      error.value = String(e);
    } finally {
      busy.value = false;
    }
  }
  const linkedIds = computed(() => [
    ...new Set(
      Array.from(
        (doc.value?.content || "").matchAll(referencePattern),
        (m) => m[1],
      ),
    ),
  ]);
  async function refreshLinks() {
    const seq = ++linkRev;
    try {
      const ids = linkedIds.value;
      const result: NoteLink[] = [];
      for (let offset = 0; offset < ids.length; offset += 1000) {
        const items = await api<NoteLink[]>(
          "NoteLinks",
          ids.slice(offset, offset + 1000),
        );
        if (seq !== linkRev) return;
        result.push(...items);
      }
      if (seq === linkRev) links.value = result;
    } catch (e) {
      if (seq === linkRev) error.value = String(e);
    }
  }
  watch(() => linkedIds.value.join("\n"), refreshLinks);
  async function insertReference(id: string) {
    if (!doc.value || busy.value) return;
    preview.value = false;
    await nextTick();
    const field = body.value;
    if (!field) return;
    const ref = "[[任务:" + id + "]]";
    const start = field.selectionEnd;
    field.setRangeText(ref, start, start, "end");
    doc.value.content = field.value;
    field.focus();
  }
  return {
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
    create,
    save,
    merge,
    remove,
    convert,
    refreshLinks,
    insertReference,
  };
}
