import { computed, nextTick, onMounted, onUnmounted, ref } from "vue";
import { api, listen, previewMode, observeUndo } from "../api";
import { type Task, shiftDay } from "../api/types";
import { useTodo } from "../stores/todo";
import { canLeaveEditor } from "./editorGuard";
import { focusTask } from "./timeTools";

export function useCommands(ui: {
  dismiss: () => void;
  locate: (id: string) => Promise<void>;
  edit: (task: Task) => Promise<void>;
  today: () => Promise<void>;
  navigate: (next: string) => Promise<boolean>;
  settings: () => Promise<void>;
}) {
  const s = useTodo();
  let lastLocalRevision = "";
  const forget = observeUndo(() => {
    const revision = String(BigInt(s.snapshot.revision) + 1n);
    return () => {
      lastLocalRevision = revision;
    };
  });
  const mode = ref("");
  const subject = ref<Task>();
  const previous = ref<{
    mode: string;
    query: string;
    position: number;
    limit: number;
    task?: Task;
  }>();
  const returning = ref(false);
  const backLabel = computed(() =>
    previous.value?.mode === "steps" ? "返回原任务" : "返回搜索结果",
  );
  const selected = () => s.taskMap.get(s.activeTask);
  async function open(kind: string, task = selected(), fromBack = false) {
    if (!(await canLeaveEditor())) return;
    ui.dismiss();
    if (!fromBack) previous.value = undefined;
    subject.value = task;
    returning.value = fromBack;
    mode.value = kind;
  }
  async function locate(id: string) {
    if (!previewMode && s.key !== "main") {
      await api("LocateTask", id);
      return;
    }
    await ui.locate(id);
  }
  async function jump(
    id: string,
    query: string,
    position: number,
    limit: number,
  ) {
    if (!previewMode && s.key !== "main" && mode.value === "search") {
      await locate(id);
      return;
    }
    previous.value = ["steps", "search"].includes(mode.value)
      ? { mode: mode.value, query, position, limit, task: subject.value }
      : undefined;
    mode.value = "";
    await nextTick();
    await locate(id);
  }
  async function back() {
    const p = previous.value;
    if (!p) return;
    if (p.mode === "steps" && p.task) {
      previous.value = undefined;
      await locate(p.task.id);
    } else await open(p.mode, p.task, true);
  }
  async function undo() {
    const revision = lastLocalRevision;
    if (!revision) {
      s.inform("当前窗口暂无可撤销操作，可从最近删除恢复任务");
      return;
    }
    if (s.saving) return;
    try {
      await api("UndoChange", revision);
      lastLocalRevision = "";
      await s.load();
      s.inform("已撤销上次任务操作");
    } catch (e) {
      s.error = String(e);
    }
  }
  async function action(id: string) {
    const t = subject.value;
    mode.value = "";
    await nextTick();
    try {
      if (id === "new") {
        if (!previewMode && s.key !== "main") {
          await api("ShowWindow", "quick");
          return;
        }
        if (await ui.navigate("tasks")) {
          await nextTick();
          document.dispatchEvent(new Event("todo:new-task"));
        }
      } else if (id === "undo") await undo();
      else if (id === "today") {
        if (await ui.navigate("tasks")) await ui.today();
      } else if (id === "edit" && t) await ui.edit(t);
      else if (id === "focus" && t) await focusTask(t);
      else if (id === "tomorrow" && t) {
        const date = shiftDay(s.boot?.today || s.date, 1);
        if (await s.move(t, date)) s.inform("已安排到 " + date);
      } else if (id === "settings") await ui.settings();
      else if (["review", "calendar"].includes(id)) await ui.navigate(id);
      else await open(id, t);
    } catch (e) {
      s.error = String(e);
    }
  }
  function steps(event: Event) {
    void open("steps", (event as CustomEvent<Task>).detail);
  }
  function request(event: Event) {
    void locate((event as CustomEvent<string>).detail);
  }
  let stop: (() => void) | undefined;
  onMounted(async () => {
    document.addEventListener("todo:steps", steps);
    document.addEventListener("todo:locate-task", request);
    if (s.key === "main")
      stop = await listen("todo:locate-task", (id) => void locate(id));
  });
  onUnmounted(() => {
    forget();
    stop?.();
    document.removeEventListener("todo:steps", steps);
    document.removeEventListener("todo:locate-task", request);
  });
  function key(e: KeyboardEvent, editing: boolean) {
    if (!(e.ctrlKey || e.metaKey) || document.querySelector("dialog[open]"))
      return false;
    const name = e.key.toLowerCase();
    if (name === "k" || (name === "p" && e.shiftKey)) {
      e.preventDefault();
      void open(name === "k" ? "commands" : "search");
      return true;
    }
    if (name === "z" && !e.shiftKey && !editing && !s.titleEditing) {
      e.preventDefault();
      void undo();
      return true;
    }
    return false;
  }
  return {
    mode,
    open,
    jump,
    previous,
    subject,
    backLabel,
    back,
    action,
    key,
    returning,
  };
}
