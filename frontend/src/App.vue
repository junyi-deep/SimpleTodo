<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from "vue";
import {
  CalendarDays,
  NotebookPen,
  ListTodo,
  Timer,
  Settings,
  Upload,
  Download,
  Search,
  CheckCheck,
  ListFilter,
  Eye,
  ListChecks,
  Check,
  Trash2,
  Copy,
  ClipboardPaste,
  Pin,
  Minus,
  Maximize2,
  X,
  ChevronLeft,
  ChevronRight,
  ChevronsUpDown,
  MoreHorizontal,
  Bell,
  AlertCircle,
  Repeat2,
  RotateCcw,
} from "lucide-vue-next";
import { useTodo } from "./stores/todo";
import { api, listen, confirmAction, previewMode } from "./api";
import {
  type Task,
  type Holiday,
  type LocalCalendarState,
  type LocalCalendarEvent,
  type Preview,
  dayString,
  parseDay,
  shiftDay,
} from "./api/types";
import { canLeaveEditor, hasDirtyEditor } from "./composables/editorGuard";
import { tagStyle } from "./composables/tags";
import MotionPresence from "./components/MotionPresence.vue";
import ConfirmDialog from "./components/ConfirmDialog.vue";
import { confirmation } from "./composables/confirmation";
import { setMotionEnabled, installControlMotion } from "./composables/motion";
import DayTimeline from "./components/DayTimeline.vue";
import TaskList from "./components/TaskList.vue";
import TaskEditor from "./components/TaskEditor.vue";
import RepeatTaskComposer from "./components/RepeatTaskComposer.vue";
import CalendarTaskScroll from "./components/CalendarTaskScroll.vue";
import { startTaskDrag, cancelTaskDrag } from "./composables/taskDrag";
import CustomSelect from "./components/CustomSelect.vue";
import FocusPanel from "./components/FocusPanel.vue";
import SettingsDialog from "./components/SettingsDialog.vue";
import LocalEventDetails from "./components/LocalEventDetails.vue";
import GanttView from "./components/GanttView.vue";
import ReviewPanel from "./components/ReviewPanel.vue";
import UpdatePrompt from "./components/UpdatePrompt.vue";
import TransferDialog from "./components/TransferDialog.vue";
const s = useTodo(),
  panel = ref("tasks"),
  listView = ref("day"),
  editor = ref<Task | null>(null),
  settingsOpen = ref(false),
  settingsTab = ref("general"),
  transfer = ref<"import" | "export" | "batch" | null>(null),
  batchAction = ref("complete"),
  batch = ref(false),
  filters = ref(false),
  depthMenu = ref(false),
  previewOpacity = ref<number | null>(null),
  search = ref(""),
  menu = ref(false),
  notices = ref(false),
  dragging = ref(false),
  holidays = ref<Holiday[]>([]),
  activeDay = ref(s.date),
  drawer = ref(false),
  month = ref(s.date.slice(0, 7)),
  calendarMode = ref("month"),
  rangeAnchor = ref(""),
  rangeEnd = ref(""),
  rangeDragging = ref(false),
  rangeMoved = ref(false),
  selectedDays = ref<string[]>([]),
  repeatDays = ref<string[] | null>(null),
  calendarMenu = ref<{ x: number; y: number } | null>(null),
  pastedText = ref(""),
  pastedPreview = ref<Preview | null>(null);
const updateInfo = ref<{ version: string; releaseURL: string } | null>(null);
const stopListeners: (() => void)[] = [];
const localCalendar = ref<LocalCalendarState>({
    sources: [],
    lastSync: 0,
    events: [],
  }),
  localCalendarError = ref(""),
  localEvent = ref<LocalCalendarEvent | null>(null),
  localCalendarBusy = ref(false);
let calendarReadRevision = 0,
  lastCalendarAttempt = 0;
function localEvents(day: string) {
  const start = new Date(day + "T00:00:00").getTime(),
    end = new Date(shiftDay(day, 1) + "T00:00:00").getTime();
  return localCalendar.value.events.filter(
    (e) => e.start < end && e.end > start,
  );
}
function eventTime(e: LocalCalendarEvent) {
  return e.allDay
    ? "全天"
    : new Date(e.start).toLocaleTimeString("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
      }) +
        "–" +
        new Date(e.end).toLocaleTimeString("zh-CN", {
          hour: "2-digit",
          minute: "2-digit",
        });
}
async function refreshLocalCalendar() {
  if (panel.value !== "calendar") return;
  lastCalendarAttempt = Date.now();
  const rev = ++calendarReadRevision;
  const from = clamp(calendarDays.value[0]),
    until = clamp(calendarDays.value.at(-1)!);
  localCalendarBusy.value = true;
  try {
    const state = await api<LocalCalendarState>(
      "SyncLocalCalendar",
      from,
      until,
    );
    if (rev === calendarReadRevision) {
      localCalendar.value = state;
      localCalendarError.value = "";
    }
  } catch (e) {
    if (rev === calendarReadRevision) {
      localCalendarError.value = e instanceof Error ? e.message : String(e);
      try {
        const cached = await api<LocalCalendarState>(
          "LocalCalendarState",
          from,
          until,
        );
        if (rev === calendarReadRevision) localCalendar.value = cached;
      } catch {}
    }
  } finally {
    if (rev === calendarReadRevision) localCalendarBusy.value = false;
  }
}
function calendarChanged() {
  void refreshLocalCalendar();
}
let poll: ReturnType<typeof setInterval>,
  previousToday = s.date;
const dateLabel = computed(() =>
  parseDay(s.date).toLocaleDateString("zh-CN", {
    month: "long",
    day: "numeric",
    weekday: "long",
  }),
);
const monthDays = computed(() => {
  const first = month.value + "-01",
    n = (parseDay(first).getDay() + 6) % 7;
  return Array.from({ length: 42 }, (_, i) => shiftDay(first, i - n));
});
const calendarDays = computed(() =>
  calendarMode.value === "month"
    ? monthDays.value
    : Array.from({ length: 7 }, (_, i) =>
        shiftDay(
          activeDay.value,
          i - ((parseDay(activeDay.value).getDay() + 6) % 7),
        ),
      ),
);
const year = computed(() => month.value.slice(0, 4)),
  monthNumber = computed(() => month.value.slice(5));
const windowState = computed(() =>
  s.boot?.windows.find((w) => w.key === s.key),
);
const keyword = computed(() =>
  panel.value === "tasks" ? search.value.trim().toLowerCase() : "",
);
watch(
  [keyword, () => JSON.stringify(s.filterTags), () => s.hideCompleted],
  () => {
    s.selected = [];
  },
);
const matches = computed(() => {
  if (!keyword.value && !s.filterTags.length) return undefined;
  const result = new Set<string>();
  const tags = new Set(
    s.tags
      .filter((tag) => tag.name.toLowerCase().includes(keyword.value))
      .map((tag) => tag.id),
  );
  for (const task of s.snapshot.tasks) {
    if (s.hideCompleted && task.status === "completed") continue;
    if (
      s.filterTags.length &&
      !task.tagIds?.some((id) => s.filterTags.includes(id))
    )
      continue;
    if (
      keyword.value &&
      ![task.title, task.description].some((text) =>
        text?.toLowerCase().includes(keyword.value),
      ) &&
      !task.tagIds?.some((id) => tags.has(id))
    )
      continue;
    let node: Task | undefined = task;
    while (node && !result.has(node.id)) {
      result.add(node.id);
      node = node.parentId ? s.taskMap.get(node.parentId) : undefined;
    }
  }
  return result;
});
const roots = computed(() =>
  s.roots.filter(
    (t) =>
      (panel.value !== "calendar" || t.date === activeDay.value) &&
      (!matches.value || matches.value.has(t.id)),
  ),
);
const completed = computed(
  () => roots.value.filter((t) => t.status === "completed").length,
);
const calendarTasks = (day: string) =>
  s.snapshot.tasks.filter(
    (t) =>
      (!t.parentId || s.boot?.settings.calendarShowChildren === "true") &&
      (t.date || s.taskMap.get(t.rootId)?.date) === day &&
      t.status !== "skipped" &&
      (s.boot?.settings.calendarShowCompleted === "true" ||
        t.status !== "completed"),
  );
const isRange = (day: string) => selectedDays.value.includes(day);
function fillRange() {
  const [a, b] = [rangeAnchor.value, rangeEnd.value].sort();
  if (!a || !b) return;
  const days: string[] = [];
  for (let d = a; d <= b && days.length < 366; d = shiftDay(d, 1)) days.push(d);
  selectedDays.value = days;
}
async function calendarContext(day: string, event: MouseEvent) {
  event.preventDefault();
  if (!(await canLeaveEditor())) return;
  if (!isRange(day)) {
    selectedDays.value = [day];
    rangeAnchor.value = rangeEnd.value = day;
    selectRange();
  }
  calendarMenu.value = {
    x: Math.min(event.clientX, innerWidth - 220),
    y: Math.min(event.clientY, innerHeight - 60),
  };
  await nextTick();
  document.querySelector<HTMLElement>(".calendar-repeat-menu button")?.focus();
}
async function composeRepeat() {
  if (!(await canLeaveEditor())) return;
  calendarMenu.value = null;
  editor.value = null;
  repeatDays.value = [...selectedDays.value].sort();
  drawer.value = true;
}
async function repeatCreated(day: string) {
  repeatDays.value = null;
  activeDay.value = day;
  if (calendarMode.value === "week" || !calendarDays.value.includes(day))
    month.value = day.slice(0, 7);
  await loadCalendar();
}
function applyTheme() {
  const theme = s.boot?.settings.theme;
  document.documentElement.dataset.theme =
    theme === "dark" ||
    (theme === "system" && matchMedia("(prefers-color-scheme: dark)").matches)
      ? "dark"
      : "light";
}
watch(() => s.boot?.settings.theme, applyTheme, { immediate: true });
watch(
  () => s.boot?.settings.animation,
  (v) => {
    document.documentElement.classList.toggle("no-motion", v === "false");
    setMotionEnabled(v !== "false");
  },
  { immediate: true },
);
let pendingDay = "";
function followNewDay() {
  if (
    !pendingDay ||
    panel.value !== "tasks" ||
    listView.value !== "day" ||
    editor.value ||
    dragging.value ||
    hasDirtyEditor() ||
    document.querySelector('[aria-label="新待办标题"]')
  )
    return;
  s.date = pendingDay;
  activeDay.value = pendingDay;
  pendingDay = "";
  void s.load();
}
watch(
  () => s.boot?.today,
  (v) => {
    if (v && v !== previousToday) {
      if (previousToday) pendingDay = v;
      previousToday = v;
      followNewDay();
    }
  },
);
watch(
  () => s.date,
  () => {
    if (panel.value === "tasks") {
      s.selected = [];
      void s.load();
    }
  },
);

function clamp(day: string) {
  return day < "2000-01-01"
    ? "2000-01-01"
    : day > "2100-12-31"
      ? "2100-12-31"
      : day;
}
async function loadCalendar() {
  if (panel.value !== "calendar") return;
  s.view = "month";
  s.date = clamp(calendarDays.value[0]);
  s.end = clamp(calendarDays.value.at(-1)!);
  await s.load();
  void refreshLocalCalendar();
}
async function chooseEditor(task: Task | null) {
  if (task?.id === editor.value?.id) return;
  if (task && !(await canLeaveEditor())) return;
  editor.value = task;
}
async function closeDrawer() {
  if (!(await canLeaveEditor())) return;
  drawer.value = false;
  repeatDays.value = null;
  calendarMenu.value = null;
  editor.value = null;
}
async function openSettings(tab: string) {
  if (!previewMode && s.key !== "settings") {
    await api("ShowSettings", tab);
    return;
  }
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  drawer.value = false;
  repeatDays.value = null;
  calendarMenu.value = null;
  settingsTab.value = tab;
  settingsOpen.value = true;
  menu.value = false;
}
async function openTransfer(mode: "import" | "export") {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  drawer.value = false;
  repeatDays.value = null;
  calendarMenu.value = null;
  transfer.value = mode;
  menu.value = false;
}
async function changeCalendar(
  kind: "year" | "month" | "mode",
  value: string | number,
) {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  drawer.value = false;
  repeatDays.value = null;
  calendarMenu.value = null;
  if (kind === "year") month.value = String(value) + month.value.slice(4);
  else if (kind === "month")
    month.value = month.value.slice(0, 5) + String(value);
  else calendarMode.value = String(value);
  if (kind !== "mode") {
    const last = new Date(
      Number(month.value.slice(0, 4)),
      Number(month.value.slice(5)),
      0,
    ).getDate();
    activeDay.value =
      month.value +
      "-" +
      String(Math.min(last, Number(activeDay.value.slice(-2)))).padStart(
        2,
        "0",
      );
  }
  await loadCalendar();
}
async function selectListDay(day: string) {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  s.date = day;
  activeDay.value = day;
}
async function openBatch(action: string) {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  batchAction.value = action;
  transfer.value = "batch";
}
async function navigate(next: string) {
  const owner = next === "tasks" ? "main" : next;
  if (!previewMode && s.key !== owner) {
    await api("ShowWindow", owner);
    return true;
  }
  if (!(await canLeaveEditor())) return false;
  settingsOpen.value = false;
  transfer.value = null;
  menu.value = false;
  filters.value = false;
  depthMenu.value = false;
  editor.value = null;
  drawer.value = false;
  repeatDays.value = null;
  calendarMenu.value = null;
  s.selected = [];
  panel.value = next;
  if (next === "calendar") {
    month.value = activeDay.value.slice(0, 7);
    await loadCalendar();
  } else {
    s.view = listView.value;
    s.date = activeDay.value;
    await s.load();
  }
  await s.run(() => api("SetView", next === "tasks" ? listView.value : next));
  return true;
}
async function toggleList() {
  if (!(await canLeaveEditor())) return;
  listView.value = listView.value === "day" ? "inbox" : "day";
  await s.run(() => api("SetView", listView.value));
  s.view = listView.value;
  search.value = "";
  s.selected = [];
  editor.value = null;
  await s.load();
}
async function step(n: number) {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  if (panel.value !== "calendar") {
    s.date = clamp(shiftDay(s.date, n));
    activeDay.value = s.date;
    return;
  }
  if (calendarMode.value === "week") {
    activeDay.value = clamp(shiftDay(activeDay.value, n * 7));
    month.value = activeDay.value.slice(0, 7);
  } else {
    const d = parseDay(month.value + "-01");
    d.setMonth(d.getMonth() + n);
    if (d.getFullYear() < 2000 || d.getFullYear() > 2100) return;
    month.value = dayString(d).slice(0, 7);
    activeDay.value = month.value + "-01";
  }
  drawer.value = false;
  repeatDays.value = null;
  calendarMenu.value = null;
  rangeAnchor.value = "";
  rangeEnd.value = "";
  selectedDays.value = [];
  await loadCalendar();
}
let dragStepping = false;
async function dragCalendarStep(event: Event) {
  if (panel.value !== "calendar" || dragStepping || hasDirtyEditor()) return;
  dragStepping = true;
  try {
    await step((event as CustomEvent<number>).detail);
  } finally {
    dragStepping = false;
  }
}
async function today() {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  activeDay.value = s.boot?.today || dayString(new Date());
  month.value = activeDay.value.slice(0, 7);
  if (panel.value === "calendar") await loadCalendar();
  else {
    s.date = activeDay.value;
    listView.value = "day";
    await s.run(() => api("SetView", "day"));
    s.view = "day";
    await s.load();
  }
}
async function pickDay(day: string, e?: MouseEvent) {
  if (day < "2000-01-01" || day > "2100-12-31") return;
  if (!(await canLeaveEditor())) return;
  if (rangeMoved.value) {
    rangeMoved.value = false;
    drawer.value = false;
    return;
  }
  activeDay.value = day;
  drawer.value = true;
  editor.value = null;
  repeatDays.value = null;
  if (e?.metaKey || e?.ctrlKey) {
    drawer.value = false;
    selectedDays.value = isRange(day)
      ? selectedDays.value.filter((d) => d !== day)
      : [...selectedDays.value, day].sort();
    if (!rangeAnchor.value) rangeAnchor.value = day;
    rangeEnd.value = day;
    selectRange();
    return;
  }
  if (e?.shiftKey && rangeAnchor.value) {
    rangeEnd.value = day;
    drawer.value = false;
  } else {
    rangeAnchor.value = day;
    rangeEnd.value = day;
  }
  fillRange();
  selectRange();
}
function calendarNativeDrag(event: DragEvent, task: Task) {
  if (task.parentId || task.status !== "pending" || s.saving) {
    event.preventDefault();
    return;
  }
  event.dataTransfer?.setData("text/plain", task.id);
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}
async function openCalendarTask(task: Task) {
  if (!(await canLeaveEditor())) return;
  const tree = await api<Task[]>("ReadTree", task.rootId);
  s.snapshot.tasks = [
    ...s.snapshot.tasks.filter((t) => t.rootId !== task.rootId),
    ...tree,
  ];
  activeDay.value =
    task.date ||
    tree.find((t) => t.id === task.rootId)?.date ||
    activeDay.value;
  drawer.value = true;
  rangeAnchor.value = activeDay.value;
  rangeEnd.value = activeDay.value;
  selectedDays.value = [activeDay.value];
  repeatDays.value = null;
  selectRange();
  s.activeTask = task.id;
  editor.value = task;
}
function selectRange() {
  s.selected = s.snapshot.tasks
    .filter((t) => !t.parentId && isRange(t.date || ""))
    .map((t) => t.id);
}
function rangeStart(day: string, e: PointerEvent) {
  if (day < "2000-01-01" || day > "2100-12-31") return;
  if (
    hasDirtyEditor() ||
    (e.target as HTMLElement).closest(".calendar-task-list")
  )
    return;
  if (e.button !== 0 || e.shiftKey || e.metaKey || e.ctrlKey) return;
  rangeDragging.value = true;
  rangeMoved.value = false;
  rangeAnchor.value = day;
  rangeEnd.value = day;
  selectedDays.value = [day];
}
function rangeOver(day: string, e: PointerEvent) {
  if (!rangeDragging.value || e.buttons !== 1) return;
  rangeMoved.value = rangeMoved.value || rangeEnd.value !== day;
  rangeEnd.value = day;
  activeDay.value = day;
  fillRange();
  selectRange();
}
function rangeStop() {
  rangeDragging.value = false;
}
async function outside(e: PointerEvent) {
  const el = e.target as HTMLElement;
  if (!el.closest(".calendar-repeat-menu")) calendarMenu.value = null;
  if (!el.closest(".tools")) menu.value = false;
  if (!el.closest(".list-filters")) filters.value = false;
  if (!el.closest(".depth-control")) depthMenu.value = false;
  if (
    drawer.value &&
    !el.closest(
      ".day-drawer,.calendar-day,.select-options,.reminder-popover,.tag-popover,.node-menu,.app-header,.calendar-repeat-menu",
    )
  ) {
    if (!(await canLeaveEditor())) return;
    drawer.value = false;
    repeatDays.value = null;
    calendarMenu.value = null;
    editor.value = null;
  }
}
async function dropDate(e: DragEvent, date: string | null) {
  const id = e.dataTransfer?.getData("text/plain") || "";
  if (!id) return;
  const t = s.taskMap.get(id) || (await s.run(() => api<Task>("FindTask", id)));
  if (!t) return;
  if (t.parentId) {
    s.inform("子任务随根任务日期移动");
    return;
  }
  if (t.date === date || !(await canLeaveEditor())) return;
  const moved = await s.move(t, date);
  if (moved) editor.value = null;
  dragging.value = false;
}
async function rootDrop(
  target: Task,
  e: DragEvent,
  placement?: "before" | "after" | "inside",
  draggedId?: string,
) {
  const sourceID = draggedId || e.dataTransfer?.getData("text/plain") || "";
  const bounds = (
    e.currentTarget as HTMLElement | null
  )?.getBoundingClientRect();
  const after =
    placement === "after" ||
    (!placement &&
      bounds &&
      !e.altKey &&
      e.clientY > bounds.top + bounds.height * 0.75);
  if (!(await canLeaveEditor())) return;
  const source = s.taskMap.get(sourceID);
  if (!source || source.id === target.id) return;
  await s.reorderRoot(source, target, !!after);
  dragging.value = false;
}
async function importLines(text: string) {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  pastedText.value = text;
  transfer.value = "import";
}
async function copySelection() {
  const sourceQuery =
    panel.value === "calendar" && rangeAnchor.value && rangeEnd.value
      ? {
          ...s.query,
          date: [...selectedDays.value].sort()[0] || rangeAnchor.value,
          end: [...selectedDays.value].sort().at(-1) || rangeEnd.value,
          limit: 10000,
        }
      : s.query;
  const text = await s.run(() =>
    api<string>("CopyTasks", sourceQuery, s.selected),
  );
  if (text !== undefined) {
    await s.run(() => api("ClipboardWrite", text));
    s.inform("已复制任务");
  }
}
async function pasteSelection() {
  if (!(await canLeaveEditor())) return;
  editor.value = null;
  await s.run(async () => {
    const text = await api<string>("ClipboardRead");
    pastedPreview.value = await api<Preview>(
      "PreviewPaste",
      text,
      rangeAnchor.value && rangeEnd.value
        ? [rangeAnchor.value, rangeEnd.value].sort()[0]
        : activeDay.value,
    );
    transfer.value = "import";
  });
}
async function pin() {
  await s.run(() =>
    api(
      "WindowConfig",
      s.key,
      windowState.value?.mode === "top" ? "normal" : "top",
      windowState.value?.opacity ?? 1,
      false,
    ),
  );
  await s.metadata();
}
async function quit() {
  if (!previewMode) {
    await api("RequestQuit");
    return;
  }
  if (await canLeaveEditor()) await api("Quit");
}
async function recover() {
  const info = await s.run(() =>
    api<{ path: string; name: string; roots: number; nodes: number } | null>(
      "PrepareRestore",
      "",
    ),
  );
  if (
    info &&
    (await confirmAction(
      `恢复「${info.name}」？${info.roots} 个根任务，${info.nodes} 个节点。原数据库文件将被保留。`,
    ))
  ) {
    await s.run(() => api("RestorePrepared", info.path));
    await s.metadata();
    await s.load();
  }
}
function confirmationFailed(e: Event) {
  s.error = String((e as CustomEvent).detail);
}
async function keyboard(e: KeyboardEvent) {
  if (e.defaultPrevented || e.isComposing) return;
  const editing = (e.target as HTMLElement).matches(
      'input,textarea,[contenteditable="true"],[role="combobox"]',
    ),
    mod = e.metaKey || e.ctrlKey;
  if (mod && e.key.toLowerCase() === "n") {
    if (!previewMode && s.key !== "main") {
      e.preventDefault();
      await api("ShowWindow", "quick");
      return;
    }
    e.preventDefault();
    if (!(await canLeaveEditor())) return;
    editor.value = null;
    if (settingsOpen.value || transfer.value) {
      settingsOpen.value = false;
      transfer.value = null;
    }
    if (panel.value === "focus") await navigate("tasks");
    if (panel.value === "calendar") drawer.value = true;
    await nextTick();
    document.dispatchEvent(new Event("todo:new-task"));
  } else if (mod && e.key.toLowerCase() === "t" && !editing) {
    e.preventDefault();
    await today();
  } else if (
    mod &&
    e.key.toLowerCase() === "c" &&
    !editing &&
    s.selected.length
  ) {
    e.preventDefault();
    await copySelection();
  } else if (
    mod &&
    e.key.toLowerCase() === "v" &&
    !editing &&
    panel.value === "calendar"
  ) {
    e.preventDefault();
    await pasteSelection();
  } else if (e.key === "Escape" && (!editing || batch.value)) {
    if (localEvent.value) {
      localEvent.value = null;
    } else if (transfer.value) {
      transfer.value = null;
    } else if (settingsOpen.value) {
      if (s.key === "settings" && !previewMode)
        await api("HideWindow", "settings");
      else settingsOpen.value = false;
    } else if (depthMenu.value) {
      depthMenu.value = false;
    } else if (filters.value) {
      filters.value = false;
    } else if (calendarMenu.value) {
      calendarMenu.value = null;
    } else if (menu.value) {
      menu.value = false;
    } else if (batch.value) {
      batch.value = false;
      s.selected = [];
    } else if (drawer.value) {
      await closeDrawer();
    } else {
      batch.value = false;
      s.selected = [];
      notices.value = false;
    }
  }
}
onMounted(async () => {
  stopListeners.push(installControlMotion());
  if (["calendar", "focus", "review"].includes(s.key)) panel.value = s.key;
  if (s.key === "settings") {
    settingsOpen.value = true;
    if (!previewMode) {
      settingsTab.value = await api<string>("InitialSettingsTab");
      stopListeners.push(
        await listen("todo:settings-tab", (tab) => (settingsTab.value = tab)),
      );
    }
  }
  await s.init();
  if (panel.value === "calendar") await loadCalendar();
  if (s.key === "main") {
    stopListeners.push(
      await listen(
        "todo:update-available",
        (info) => (updateInfo.value = info),
      ),
    );
    stopListeners.push(
      await listen("todo:update-skipped", () => (updateInfo.value = null)),
    );
    try {
      updateInfo.value = await api("AutomaticUpdate");
    } catch {}
  }
  previousToday = s.boot?.today || s.date;
  try {
    holidays.value = await api<Holiday[]>("Holidays");
  } catch (e) {
    s.error = String(e);
  }
  stopListeners.push(
    await listen("todo:quick-entry", async () => {
      if (s.key === "main") {
        await navigate("tasks");
        document.dispatchEvent(new Event("todo:new-task"));
      }
    }),
  );
  stopListeners.push(
    await listen("todo:navigate", async (value) => {
      if (value === "calendar" || value === "overview")
        await navigate("calendar");
      else if (value === "focus") await navigate("focus");
      else {
        await navigate("tasks");
        if (value === "quick") {
          await nextTick();
          document.dispatchEvent(new Event("todo:new-task"));
        }
      }
    }),
  );
  if (!previewMode) {
    await api("RegisterWindow", s.key);
    stopListeners.push(
      await listen("todo:check-quit", async (data) => {
        if (data.key !== s.key) return;
        let allow = true;
        if (hasDirtyEditor()) {
          await api("ShowWindow", s.key);
          allow = await canLeaveEditor();
        }
        if (allow && s.key === "main" && (await api<boolean>("QuitStatus"))) {
          await api("ShowWindow", "main");
          allow = await confirmAction(
            "有专注或近期提醒，退出后将停止后台提醒。仍然退出？",
          );
        }
        await api("RespondQuit", s.key, data.token, allow);
      }),
    );
  }
  stopListeners.push(
    await listen("todo:notification", async (data) => {
      if (s.key !== "main") return;
      if (data?.sourceType !== "task" || !data.sourceId) {
        await navigate("focus");
        return;
      }
      try {
        const root = await api<Task>("FindTask", data.sourceId);
        if (!(await navigate("tasks"))) return;

        listView.value = root.date ? "day" : "inbox";
        await s.run(() => api("SetView", listView.value));
        s.view = listView.value;
        activeDay.value = root.date || s.boot?.today || s.date;
        s.date = activeDay.value;
        await s.load();
        await nextTick();
        document
          .querySelector<HTMLElement>(`[data-node="${root.id}"]`)
          ?.focus();
      } catch (e) {
        s.inform("提醒对应的任务可能已被删除");
      }
    }),
  );
  poll = setInterval(async () => {
    if (!previewMode && !(await api<boolean>("WindowVisible", s.key))) return;
    followNewDay();
    void s.metadata().catch(() => {});
    if (
      panel.value === "calendar" &&
      localCalendar.value.sources.length &&
      !localCalendarBusy.value &&
      Date.now() - lastCalendarAttempt > 300000
    )
      void refreshLocalCalendar();
    void s.load();
  }, 5000);
  document.addEventListener("keydown", keyboard);
  document.addEventListener("pointerdown", outside);
  document.addEventListener("pointerup", rangeStop);
  document.addEventListener("todo:calendar-step", dragCalendarStep);
  document.addEventListener("todo:local-calendar-changed", calendarChanged);
  window.addEventListener("todo:confirm-error", confirmationFailed);
  matchMedia("(prefers-color-scheme: dark)").addEventListener(
    "change",
    applyTheme,
  );
});
onUnmounted(() => {
  cancelTaskDrag();
  clearInterval(poll);
  stopListeners.forEach((fn) => fn());
  document.removeEventListener("keydown", keyboard);
  document.removeEventListener("pointerdown", outside);
  document.removeEventListener("pointerup", rangeStop);
  document.removeEventListener("todo:calendar-step", dragCalendarStep);
  document.removeEventListener("todo:local-calendar-changed", calendarChanged);
  window.removeEventListener("todo:confirm-error", confirmationFailed);
  matchMedia("(prefers-color-scheme: dark)").removeEventListener(
    "change",
    applyTheme,
  );
});
</script>
<template>
  <UpdatePrompt
    v-if="updateInfo"
    :info="updateInfo"
    @close="updateInfo = null"
  />
  <main
    class="app-shell compact-app"
    :class="{
      'calendar-view': panel === 'calendar',
      'on-mac': s.boot?.capabilities.platform === 'darwin',
    }"
    :style="{ '--window-alpha': previewOpacity ?? windowState?.opacity ?? 1 }"
    :inert="s.maintenance || undefined"
    @dragend="dragging = false"
  >
    <header
      class="app-header"
      @dblclick.self="s.run(() => api('WindowAction', 'maximize'))"
    >
      <strong class="brand">SimpleTodo</strong>
      <nav class="header-actions" aria-label="窗口与视图">
        <div class="view-actions" role="group" aria-label="切换视图">
          <button
            class="icon-button"
            :class="{ active: panel === 'tasks' && !settingsOpen }"
            aria-label="任务列表"
            title="任务列表"
            @click="navigate('tasks')"
          >
            <ListTodo :size="16" />
          </button>
          <button
            class="icon-button"
            :class="{ active: panel === 'calendar' && !settingsOpen }"
            aria-label="日历视图"
            title="日历视图"
            @click="navigate('calendar')"
          >
            <CalendarDays :size="16" />
          </button>
          <button
            class="icon-button"
            :class="{ active: panel === 'focus' && !settingsOpen }"
            aria-label="专注与倒计时"
            title="专注与倒计时"
            @click="navigate('focus')"
          >
            <Timer :size="16" />
          </button>
          <button
            class="icon-button"
            :class="{ active: panel === 'review' }"
            aria-label="复盘视图"
            title="复盘"
            @click="navigate('review')"
          >
            <NotebookPen :size="16" />
          </button>
        </div>
        <span class="toolbar-divider" aria-hidden="true" />
        <button
          class="icon-button"
          :class="{ active: windowState?.mode === 'top' }"
          aria-label="固定窗口"
          title="固定窗口"
          @click="pin"
        >
          <Pin :size="14" />
        </button>
        <div class="tools">
          <button
            :aria-expanded="menu"
            class="icon-button"
            aria-label="工具菜单"
            @click.prevent="menu = !menu"
          >
            <MoreHorizontal :size="17" />
          </button>
          <MotionPresence
            ><div v-if="menu" class="menu">
              <button @click="openSettings('general')">
                <Settings :size="14" />设置</button
              ><button @click="openTransfer('import')">
                <Upload :size="14" />导入待办</button
              ><button @click="openTransfer('export')">
                <Download :size="14" />导出待办</button
              ><button
                @click="
                  notices = !notices;
                  menu = false;
                "
              >
                <Bell :size="14" />错过的提醒 {{ s.boot?.notices.length || 0 }}
              </button>
              <hr />
              <button @click="openSettings('about')">帮助与关于</button
              ><button
                @click="
                  quit();
                  menu = false;
                "
              >
                退出 SimpleTodo
              </button>
            </div></MotionPresence
          >
        </div>
        <button
          class="icon-button"
          aria-label="最小化窗口"
          title="最小化"
          @click="s.run(() => api('WindowAction', 'minimize'))"
        >
          <Minus :size="15" />
        </button>
        <button
          class="icon-button"
          aria-label="放大或还原窗口"
          title="放大 / 还原"
          @click="s.run(() => api('WindowAction', 'maximize'))"
        >
          <Maximize2 :size="14" />
        </button>
        <button
          class="icon-button window-close"
          aria-label="关闭窗口"
          title="关闭"
          @click="s.run(() => api('WindowAction', 'close'))"
        >
          <X :size="15" />
        </button>
      </nav>
    </header>
    <section v-if="s.boot?.startupError" class="recovery-panel">
      <h1>恢复任务数据</h1>
      <p role="alert">{{ s.boot.startupError }}</p>
      <button class="button primary" @click="recover">选择完整备份恢复</button>
    </section>
    <SettingsDialog
      @window-opacity="previewOpacity = $event"
      v-else-if="settingsOpen"
      :initial-tab="settingsTab"
      @close="
        s.key === 'settings'
          ? api('HideWindow', 'settings')
          : (settingsOpen = false)
      "
    />
    <TransferDialog
      v-else-if="transfer"
      :mode="transfer"
      :action="batchAction"
      :initial="pastedPreview"
      :initial-text="pastedText"
      @close="
        transfer = null;
        pastedPreview = null;
        pastedText = '';
      "
    />
    <FocusPanel v-else-if="panel === 'focus'" />
    <ReviewPanel v-else-if="panel === 'review'" />
    <template v-else>
      <section v-if="panel === 'tasks'" class="planning-bar">
        <div class="list-heading">
          <button
            class="view-switch"
            @click="toggleList"
            @dragover.prevent
            @drop="dropDate($event, null)"
          >
            {{ listView === "day" ? "日计划" : "收集箱"
            }}<ChevronsUpDown :size="13" /></button
          ><span class="muted small">{{
            listView === "day" ? dateLabel : "全部任务"
          }}</span
          ><span class="grow" /><button
            class="icon-button"
            aria-label="打开设置"
            title="设置"
            @click="openSettings('general')"
          >
            <Settings :size="14" />
          </button>
        </div>
        <DayTimeline
          v-if="listView === 'day'"
          :date="s.date"
          :today="s.boot?.today"
          @select="selectListDay"
          @step="step"
          @today="today"
          @drop="(event, day) => dropDate(event, day)"
        />
      </section>
      <section v-else class="calendar-toolbar">
        <div class="calendar-month-picker">
          <CustomSelect
            :model-value="year"
            @update:model-value="changeCalendar('year', $event)"
            aria-label="年份"
            ><option v-for="y in 101" :key="y" :value="String(1999 + y)">
              {{ 1999 + y }}年
            </option></CustomSelect
          ><CustomSelect
            :model-value="monthNumber"
            @update:model-value="changeCalendar('month', $event)"
            aria-label="月份"
            ><option
              v-for="m in 12"
              :key="m"
              :value="String(m).padStart(2, '0')"
            >
              {{ m }}月
            </option></CustomSelect
          >
        </div>
        <span class="grow calendar-selection-hint">{{
          selectedDays.length > 1
            ? `已选 ${selectedDays.length} 天 · 右键创建范围任务`
            : "拖选或 ⌘/Ctrl 点选日期"
        }}</span
        ><button
          v-if="localCalendar.sources.length"
          class="icon-button"
          :disabled="localCalendarBusy"
          aria-label="刷新本机日程"
          title="刷新本机日程"
          @click="refreshLocalCalendar"
        >
          <RotateCcw :size="14" /></button
        ><CustomSelect
          :model-value="calendarMode"
          @update:model-value="changeCalendar('mode', $event)"
          aria-label="日历范围"
          ><option value="month">月视图</option>
          <option value="week">周视图</option>
          <option value="gantt">甘特图</option></CustomSelect
        ><label class="check-label small"
          ><input
            type="checkbox"
            :checked="s.boot?.settings.calendarShowChildren === 'true'"
            @change="
              s.setting(
                'calendarShowChildren',
                ($event.target as HTMLInputElement).checked ? 'true' : 'false',
              )
            "
          />子任务</label
        ><label class="check-label small"
          ><input
            type="checkbox"
            aria-label="显示已完成任务"
            :checked="s.boot?.settings.calendarShowCompleted === 'true'"
            @change="
              s.setting(
                'calendarShowCompleted',
                String(($event.target as HTMLInputElement).checked),
              )
            "
          />已完成</label
        ><button class="icon-button" aria-label="上一个周期" @click="step(-1)">
          <ChevronLeft :size="15" /></button
        ><button class="text-button" @click="today">今天</button
        ><button class="icon-button" aria-label="下一个周期" @click="step(1)">
          <ChevronRight :size="15" />
        </button>
      </section>
      <div v-if="panel === 'tasks'" class="list-toolbar">
        <label class="search-control"
          ><Search :size="13" /><input
            v-model="search"
            placeholder="搜索任务"
            aria-label="搜索当前视图"
            @keydown.esc="search = ''" /></label
        ><button
          v-if="search"
          class="icon-button"
          aria-label="清空搜索"
          @click="search = ''"
        >
          <X :size="13" />
        </button>
        <div class="list-filters">
          <button
            class="icon-button"
            :class="{ 'filter-on': s.filterTags.length || s.hideCompleted }"
            aria-label="过滤显示"
            title="过滤显示"
            :aria-expanded="filters"
            aria-controls="task-filters"
            @click="filters = !filters"
          >
            <ListFilter :size="16" />
          </button>
          <div
            v-if="filters"
            id="task-filters"
            v-motion:popover
            class="filter-popover"
            role="group"
            aria-label="任务显示过滤"
            @keydown.esc.stop="filters = false"
          >
            <label
              ><input
                type="checkbox"
                :checked="!s.hideCompleted"
                :disabled="s.saving"
                @change="
                  s.setFilter(
                    'Completed',
                    ($event.target as HTMLInputElement).checked,
                  )
                "
              />显示已完成的任务</label
            >
            <div class="filter-tag-options">
              <small class="muted">标签（匹配任意所选标签）</small
              ><label v-for="tag in s.tags" :key="tag.id"
                ><input
                  :checked="s.filterTags.includes(tag.id)"
                  type="checkbox"
                  @change="
                    s.setTagFilters(
                      ($event.target as HTMLInputElement).checked
                        ? [...s.filterTags, tag.id]
                        : s.filterTags.filter((id) => id !== tag.id),
                    )
                  "
                /><span class="tag-chip" :style="tagStyle(tag)">{{
                  tag.name
                }}</span></label
              ><button
                v-if="s.filterTags.length"
                class="text-button"
                @click="s.setTagFilters([])"
              >
                清除标签筛选
              </button>
            </div>
          </div>
        </div>
        <div class="depth-control">
          <button
            class="icon-button"
            aria-label="展开层级"
            title="展开层级"
            :aria-expanded="depthMenu"
            @click="depthMenu = !depthMenu"
          >
            <Eye :size="16" />
          </button>
          <div
            v-if="depthMenu"
            v-motion:popover
            class="filter-popover depth-popover"
            role="group"
            aria-label="任务展开层级"
            @keydown.esc.stop="depthMenu = false"
          >
            <label for="task-depth">显示到第 {{ s.expandDepth }} 层</label>
            <input
              id="task-depth"
              aria-label="显示层级"
              type="range"
              min="1"
              max="5"
              step="1"
              :value="s.expandDepth"
              :disabled="s.saving"
              @input="
                s.depthPreview = Number(
                  ($event.target as HTMLInputElement).value,
                )
              "
              @change="
                s.setExpandDepth(
                  Number(($event.target as HTMLInputElement).value),
                )
              "
            />
            <div class="depth-scale"><span>1 层</span><span>5 层</span></div>
            <div class="depth-commands">
              <button @click="s.resetExpansion(5)">全部展开</button>
              <button @click="s.resetExpansion(1)">全部折叠</button>
              <button @click="s.resetExpansion()">恢复默认层级</button>
            </div>
            <label
              ><input
                type="checkbox"
                :checked="s.boot?.settings.showTags === 'true'"
                @change="
                  s.setting(
                    'showTags',
                    ($event.target as HTMLInputElement).checked
                      ? 'true'
                      : 'false',
                  )
                "
              />显示标签</label
            >
          </div>
        </div>
        <button
          class="icon-button"
          :class="{ active: batch }"
          :aria-label="batch ? '完成选择' : '选择'"
          :title="batch ? '完成选择' : '选择'"
          :aria-pressed="batch"
          @click="
            batch = !batch;
            s.selected = [];
          "
        >
          <Check v-if="batch" :size="16" /><ListChecks v-else :size="16" />
        </button>
        <template v-if="batch"
          ><button
            class="icon-button"
            aria-label="批量完成"
            :disabled="!s.selected.length"
            @click="openBatch('complete')"
          >
            <CheckCheck :size="15" /></button
          ><button
            class="icon-button"
            aria-label="批量取消完成"
            :disabled="!s.selected.length"
            @click="openBatch('pending')"
          >
            <ListTodo :size="15" /></button
          ><button
            class="icon-button"
            aria-label="批量删除"
            :disabled="!s.selected.length"
            @click="openBatch('delete')"
          >
            <Trash2 :size="14" /></button
        ></template>
      </div>
      <div
        v-if="
          s.selected.length && panel === 'calendar' && rangeAnchor !== rangeEnd
        "
        class="batch-bar"
      >
        <span>已选 {{ s.selected.length }} 项</span><span class="grow" /><button
          class="icon-button"
          aria-label="批量完成"
          @click="openBatch('complete')"
        >
          <CheckCheck :size="15" /></button
        ><button
          class="icon-button"
          aria-label="批量取消完成"
          @click="openBatch('pending')"
        >
          <ListTodo :size="15" /></button
        ><button
          class="icon-button"
          aria-label="复制任务"
          @click="copySelection"
        >
          <Copy :size="14" /></button
        ><button
          class="icon-button"
          aria-label="粘贴到选中日期"
          @click="pasteSelection"
        >
          <ClipboardPaste :size="14" /></button
        ><button
          class="icon-button"
          aria-label="批量删除"
          @click="openBatch('delete')"
        >
          <Trash2 :size="14" />
        </button>
      </div>
      <TaskList
        v-if="panel === 'tasks'"
        :roots="roots"
        :matches="matches"
        :keyword="keyword"
        :date="listView === 'inbox' ? null : s.date"
        :editing="editor?.id"
        :batch="batch"
        @edit="chooseEditor"
        @drag="dragging = true"
        @drop="rootDrop"
        @paste="importLines"
      />
      <footer
        v-if="panel === 'tasks'"
        v-motion="completed"
        class="list-footer"
        aria-label="任务完成统计"
      >
        <span
          v-if="roots.length && completed === roots.length"
          v-motion
          class="all-done"
          ><CheckCheck :size="13" /> 都完成了</span
        >
        {{ completed }} / {{ roots.length }} 已完成
      </footer>
      <GanttView
        v-else-if="calendarMode === 'gantt'"
        :start="month + '-01'"
        :show-children="s.boot?.settings.calendarShowChildren === 'true'"
        :show-completed="s.boot?.settings.calendarShowCompleted === 'true'"
        @edit="openCalendarTask"
        @changed="loadCalendar"
      />
      <section
        v-else
        class="calendar-workspace"
        :class="{ 'week-mode': calendarMode === 'week' }"
      >
        <div class="month-weekdays">
          <span v-for="d in ['一', '二', '三', '四', '五', '六', '日']" :key="d"
            >周{{ d }}</span
          >
        </div>
        <div v-motion="calendarMode + calendarDays[0]" class="calendar-grid">
          <div
            v-for="day in calendarDays"
            :key="day"
            class="calendar-day"
            :class="{
              outside: calendarMode === 'month' && day.slice(0, 7) !== month,
              today: day === s.boot?.today,
              selected: drawer && day === activeDay,
              inrange: isRange(day) && selectedDays.length > 1,
              weekend: [0, 6].includes(parseDay(day).getDay()),
            }"
            :data-day="day"
            role="group"
            :aria-label="'日历日期 ' + day"
            @pointerdown="rangeStart(day, $event)"
            @pointerenter="rangeOver(day, $event)"
            @click="pickDay(day, $event)"
            @contextmenu="calendarContext(day, $event)"
            @dragover.prevent
            @drop="dropDate($event, day)"
          >
            <button
              class="calendar-number"
              :aria-label="day"
              :disabled="day < '2000-01-01' || day > '2100-12-31'"
            >
              {{ Number(day.slice(-2))
              }}<small v-if="holidays.find((h) => h.date === day)">{{
                holidays.find((h) => h.date === day)?.name
              }}</small>
            </button>
            <CalendarTaskScroll :label="day + ' 任务'">
              <button
                v-for="event in localEvents(day)"
                :key="event.id"
                class="calendar-task local-calendar-event"
                :title="eventTime(event) + ' ' + event.title"
                :aria-label="'查看本机日程：' + event.title"
                @pointerdown.stop
                @click.stop="localEvent = event"
              >
                {{ eventTime(event) }} {{ event.title }}
              </button>
              <button
                v-for="t in calendarTasks(day)"
                :key="t.id"
                class="calendar-task"
                :class="{ done: t.status === 'completed' }"
                :title="
                  t.parentId
                    ? t.title + '（跟随主任务日期）'
                    : t.status === 'pending'
                      ? t.title + '（拖动调整当天日期）'
                      : t.title
                "
                :data-calendar-task="t.id"
                :aria-label="'编辑任务：' + t.title"
                :draggable="!t.parentId && t.status === 'pending' && !s.saving"
                @pointerdown.stop="
                  !t.parentId &&
                  t.status === 'pending' &&
                  !s.saving &&
                  startTaskDrag($event, t.id)
                "
                @click.stop="openCalendarTask(t)"
                @dragstart.stop="calendarNativeDrag($event, t)"
              >
                {{ t.title }}
              </button>
            </CalendarTaskScroll>
          </div>
        </div>
        <MotionPresence kind="drawer"
          ><aside v-if="drawer" class="day-drawer" aria-label="日期任务抽屉">
            <header class="drawer-header">
              <div>
                <h2>
                  {{
                    repeatDays
                      ? "创建范围任务"
                      : parseDay(activeDay).toLocaleDateString("zh-CN", {
                          month: "long",
                          day: "numeric",
                          weekday: "long",
                        })
                  }}
                </h2>
                <small>{{
                  repeatDays
                    ? "已选 " + repeatDays.length + " 天 · 设置任务时间范围"
                    : roots.length + " 项任务"
                }}</small>
              </div>
              <button
                class="icon-button"
                aria-label="关闭日期任务"
                @click="closeDrawer"
              >
                <X :size="16" />
              </button>
            </header>
            <RepeatTaskComposer
              v-if="repeatDays"
              :days="repeatDays"
              @close="repeatDays = null"
              @created="repeatCreated"
            />
            <TaskEditor
              v-else-if="editor"
              :key="editor.id"
              :task="editor"
              embedded
              @close="editor = null"
            />
            <TaskList
              v-else
              :roots="roots"
              :date="activeDay"
              @edit="chooseEditor"
              @drag="dragging = true"
              @drop="rootDrop"
              @paste="importLines"
            />
            <section
              v-if="!editor && !repeatDays && localEvents(activeDay).length"
              class="local-day-events"
              aria-label="当天本机日程"
            >
              <h3>本机日程</h3>
              <button
                v-for="event in localEvents(activeDay)"
                :key="event.id"
                @click="localEvent = event"
              >
                <small>{{ eventTime(event) }}</small
                ><span>{{ event.title }}</span>
              </button>
            </section>
          </aside></MotionPresence
        >
      </section>
      <p
        v-if="panel === 'calendar' && localCalendarError"
        class="calendar-read-error"
        role="alert"
      >
        {{ localCalendarError }}
      </p>
      <section v-if="notices" v-motion:popover class="notice-panel">
        <header>
          <strong>错过的提醒</strong
          ><button
            class="icon-button"
            aria-label="关闭提醒记录"
            @click="notices = false"
          >
            <X :size="14" />
          </button>
        </header>
        <p v-if="!s.boot?.notices.length" class="muted">没有错过的提醒。</p>
        <p v-for="n in s.boot?.notices" :key="n.id">
          {{ n.title }} <small>{{ new Date(n.fireAt).toLocaleString() }}</small>
        </p>
        <button
          v-if="s.boot?.notices.length"
          class="text-button"
          @click="s.run(() => api('DismissNotices')).then(() => s.metadata())"
        >
          清空记录
        </button>
      </section>
    </template>
    <div
      v-if="s.error && !settingsOpen && !transfer"
      class="error-banner"
      role="alert"
    >
      <AlertCircle :size="14" /><span>{{ s.error }}</span
      ><button
        class="text-button"
        @click="
          s.error = '';
          s.load();
        "
      >
        重新加载任务</button
      ><button
        class="icon-button"
        aria-label="关闭错误提示"
        @click="s.error = ''"
      >
        <X :size="13" />
      </button>
    </div>
    <MotionPresence kind="popover"
      ><div
        v-if="calendarMenu"
        class="calendar-repeat-menu"
        role="menu"
        aria-label="日期操作"
        :style="{ left: calendarMenu.x + 'px', top: calendarMenu.y + 'px' }"
        @keydown.esc.stop.prevent="calendarMenu = null"
      >
        <button role="menuitem" @click="composeRepeat">
          <Repeat2 :size="15" />创建范围任务
        </button>
      </div></MotionPresence
    >
    <MotionPresence kind="toast"
      ><div v-if="s.toast" class="toast" role="status">
        {{ s.toast }}
      </div></MotionPresence
    >
  </main>
  <ConfirmDialog
    v-if="confirmation"
    :key="confirmation.id"
    :request="confirmation"
  />
  <LocalEventDetails
    v-if="localEvent"
    :event="localEvent"
    @close="localEvent = null"
  />
  <div v-if="s.maintenance" class="maintenance-mask" role="status">
    正在处理数据，请稍候…
  </div>
</template>
