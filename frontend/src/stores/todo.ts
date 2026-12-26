import { siblingPreview } from "../composables/siblingMove";
import { type TaskProjection } from "../composables/taskDrag";
import type { CaptureSave } from "../composables/capture";
import { defineStore } from "pinia";
import { ref, computed, watch, onScopeDispose, nextTick } from "vue";
import { api, listen, confirmAction } from "../api";
import {
  dayString,
  type Task,
  type Tag,
  type Snapshot,
  type Boot,
  type Query,
} from "../api/types";

export const useTodo = defineStore("todo", () => {
  const key = new URLSearchParams(location.search).get("window") || "main";
  const date = ref(dayString(new Date())),
    view = ref(key === "overview" ? "month" : "day"),
    end = ref(date.value),
    limit = ref(500);
  const snapshot = ref<Snapshot>({
    tasks: [],
    counts: {},
    revision: "0",
    today: date.value,
    truncated: false,
  });
  const boot = ref<Boot | null>(null),
    error = ref(""),
    maintenance = ref(false),
    toast = ref(""),
    loading = ref(true),
    saving = ref(false),
    selected = ref<string[]>([]),
    activeTask = ref(""),
    titleEditing = ref(""),
    tags = ref<Tag[]>([]),
    filterTags = ref<string[]>([]),
    sortMode = ref("manual"),
    depthPreview = ref<number | null>(null),
    expansion = ref<Record<string, boolean>>({});
  let expansionQueue = Promise.resolve();
  function taskDepth(t: Task) {
    let depth = 0;
    while (t.parentId && depth < 200) {
      depth++;
      const p = taskMap.value.get(t.parentId);
      if (!p) break;
      t = p;
    }
    return depth;
  }
  function isExpanded(t: Task) {
    return depthPreview.value !== null
      ? taskDepth(t) < expandDepth.value - 1
      : (expansion.value[t.logicalId || t.id] ??
          taskDepth(t) < expandDepth.value - 1);
  }
  function saveExpansion(patch: Record<string, boolean>) {
    const keys = Object.fromEntries(
      Object.entries(patch).map(([id, open]) => [
        taskMap.value.get(id)?.logicalId || id,
        open,
      ]),
    );
    expansion.value = { ...expansion.value, ...keys };
    expansionQueue = expansionQueue
      .catch(() => {})
      .then(() => api("SaveTaskExpansion", patch));
    return expansionQueue.catch((e) => {
      error.value = "展开状态未保存：" + message(e);
    });
  }
  async function resetExpansion(depth = expandDepth.value) {
    await saveExpansion(
      Object.fromEntries(
        snapshot.value.tasks.map((t) => [t.id, taskDepth(t) < depth - 1]),
      ),
    );
  }
  const expandDepth = computed(
    () => depthPreview.value ?? Number(boot.value?.settings.expandDepth || 2),
  );
  async function setExpandDepth(value: number) {
    try {
      await setting("expandDepth", String(value));
      await resetExpansion(value);
    } finally {
      depthPreview.value = null;
    }
  }
  const filterView = computed(() => (view.value === "inbox" ? "inbox" : "day"));
  let tagFilterSaving = 0;
  watch(
    [view, () => boot.value?.settings[filterView.value + "FilterTags"]],
    () => {
      if (view.value === "month") {
        filterTags.value = [];
        return;
      }
      if (tagFilterSaving) return;
      try {
        filterTags.value = JSON.parse(
          boot.value?.settings[filterView.value + "FilterTags"] || "[]",
        );
      } catch {
        filterTags.value = [];
      }
    },
    { immediate: true },
  );
  async function setTagFilters(ids: string[]) {
    selected.value = [];
    excludeTags.value = excludeTags.value.filter((id) => !ids.includes(id));
    filterTags.value = ids;
    tagFilterSaving++;
    try {
      await setting(filterView.value + "FilterTags", JSON.stringify(ids));
    } finally {
      tagFilterSaving--;
    }
  }
  const searchText = ref(""),
    tagMode = ref("any"),
    excludeTags = ref<string[]>([]),
    scheduleFilter = ref(""),
    waitingFilter = ref(""),
    showAll = ref(false);
  watch(view, () => {
    scheduleFilter.value = "";
    showAll.value = false;
    tagMode.value = "any";
    excludeTags.value = [];
    waitingFilter.value = "";
  });
  const hideCompleted = computed(() => {
    if (showAll.value) return false;
    if (view.value === "month")
      return boot.value?.settings.calendarShowCompleted !== "true";
    return (
      (boot.value?.settings[filterView.value + "ShowCompleted"] ??
        (filterView.value === "day" ? "true" : "false")) !== "true"
    );
  });
  const showRecurring = computed(
    () => boot.value?.settings[filterView.value + "ShowRecurring"] !== "false",
  );
  async function setFilter(kind: "Completed" | "Recurring", checked: boolean) {
    await setting(filterView.value + "Show" + kind, String(checked));
    selected.value = [];
  }
  const query = computed<Query>(() => ({
    view: view.value === "inbox" ? "all" : view.value,
    date: date.value,
    end: view.value === "month" ? end.value : date.value,
    limit: view.value === "month" ? 10000 : limit.value,
    filter:
      view.value === "month" || view.value === "pending"
        ? undefined
        : {
            text: showAll.value ? "" : searchText.value,
            tags: showAll.value ? [] : filterTags.value,
            mode: showAll.value ? "any" : tagMode.value,
            exclude: showAll.value ? [] : excludeTags.value,
            hideCompleted: hideCompleted.value,
            schedule: showAll.value ? "" : scheduleFilter.value,
            waiting: showAll.value
              ? ""
              : waitingFilter.value || (view.value === "day" ? "active" : ""),
          },
  }));
  function origin(t: Task) {
    if (!t.date) return 2;
    if (
      (t.plannedEnd && dayString(new Date(t.plannedEnd)) < t.date) ||
      (t.originalDate && t.originalDate < t.date && !t.seriesId)
    )
      return 0;
    return t.startAt && dayString(new Date(t.startAt)) < t.date ? 1 : 2;
  }
  const trees = computed(() => {
    const grouped = new Map<string, Task[]>();
    for (const task of snapshot.value.tasks) {
      let branch = grouped.get(task.rootId);
      if (!branch) grouped.set(task.rootId, (branch = []));
      branch.push(task);
    }
    return grouped;
  });
  const roots = computed(() => {
    let list = snapshot.value.tasks.filter(
      (t) => !t.parentId && t.status !== "skipped",
    );
    if (hideCompleted.value)
      list = list.filter((t) => t.status !== "completed");

    return list.sort((a, b) => {
      if (
        view.value === "day" &&
        sortMode.value === "origin" &&
        origin(a) !== origin(b)
      )
        return origin(a) - origin(b);
      const ranks = snapshot.value.ranks;
      if (ranks && ranks[a.id] !== ranks[b.id])
        return (ranks[b.id] || 0) - (ranks[a.id] || 0);

      if (view.value === "pending" && a.date !== b.date)
        return a.date === null
          ? 1
          : b.date === null
            ? -1
            : a.date.localeCompare(b.date);
      if (
        boot.value?.settings.completedBottom === "true" &&
        a.status !== b.status
      )
        return a.status === "completed" ? 1 : -1;
      if (sortMode.value === "color") {
        const order = [
          "red",
          "orange",
          "yellow",
          "green",
          "blue",
          "purple",
          "none",
        ];
        const n =
          order.indexOf(a.color || "none") - order.indexOf(b.color || "none");
        if (n) return n;
      }
      return a.order - b.order || a.id.localeCompare(b.id);
    });
  });
  const taskMap = computed(
    () => new Map(snapshot.value.tasks.map((t) => [t.id, t])),
  );
  let request = 0,
    refreshTimer: ReturnType<typeof setTimeout> | undefined;
  async function load() {
    clearTimeout(filterTimer);
    if (boot.value?.startupError) {
      loading.value = false;
      return;
    }
    const current = ++request;
    try {
      const result = await api<Snapshot>("Query", query.value);
      if (current === request) {
        const focused =
          globalThis.document?.activeElement?.closest<HTMLElement>(
            "[data-node]",
          );
        const allRows = focused
          ? Array.from(document.querySelectorAll<HTMLElement>("[data-node]"))
          : [];
        const position = focused ? allRows.indexOf(focused) : -1;
        snapshot.value = result;
        if (
          focused &&
          position >= 0 &&
          !result.tasks.some((t) => t.id === focused.dataset.node)
        ) {
          void nextTick(() => {
            if (
              document.activeElement !== document.body &&
              document.activeElement !== focused &&
              !focused.contains(document.activeElement)
            )
              return;
            const available = Array.from(
              document.querySelectorAll<HTMLElement>("[data-node]"),
            ).filter(
              (n) =>
                !n.closest("[inert]") &&
                result.tasks.some((t) => t.id === n.dataset.node),
            );
            (
              available[Math.min(available.length - 1, position)] ||
              document.querySelector<HTMLElement>('[aria-label="新增待办"]')
            )?.focus({ preventScroll: true });
          });
        }
        const ids = new Set(result.tasks.map((t) => t.id));
        selected.value = selected.value.filter((id) => ids.has(id));
      }
    } catch (e) {
      if (current === request) error.value = message(e);
    } finally {
      if (current === request) loading.value = false;
    }
  }
  let filterTimer: ReturnType<typeof setTimeout>;
  watch(
    () => JSON.stringify(query.value.filter),
    (_value, previous) => {
      if (!boot.value || view.value === "month") return;
      clearTimeout(filterTimer);
      limit.value = 500;
      selected.value = [];
      filterTimer = setTimeout(() => void load(), searchText.value ? 100 : 0);
    },
  );
  let timezoneSync = false,
    lastInstallWarning = "";
  async function metadata() {
    boot.value = await api<Boot>("Boot");
    const warning =
      boot.value.warnings?.find((w) => w.startsWith("上次自动升级")) || "";
    if (warning && warning !== lastInstallWarning) inform(warning);
    lastInstallWarning = warning;

    tags.value = boot.value.startupError ? [] : await api<Tag[]>("Tags");
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (
      !boot.value.startupError &&
      zone &&
      boot.value.timezone &&
      boot.value.timezone !== zone &&
      !timezoneSync
    ) {
      timezoneSync = true;
      try {
        await api<number>("SetTimezone", zone);
        boot.value = await api<Boot>("Boot");
      } finally {
        timezoneSync = false;
      }
    }
  }
  async function requestNotifications() {
    if (
      boot.value?.notificationAllowed ||
      boot.value?.settings.notificationPrompted === "true"
    )
      return;
    try {
      await api("Settings", { notificationPrompted: "true" });
      await api("Permission");
      await metadata();
      if (!boot.value?.notificationAllowed)
        inform("通知未获授权，可在设置中查看系统指引；任务已保存");
    } catch (e) {
      inform("内容已保存，通知授权未完成，可在设置中重试");
    }
  }
  function message(e: unknown) {
    return e instanceof Error ? e.message : String(e);
  }
  function inform(text: string) {
    toast.value = text;
    setTimeout(() => {
      if (toast.value === text) toast.value = "";
    }, 3500);
  }
  async function run<T>(fn: () => Promise<T>): Promise<T | undefined> {
    if (maintenance.value) {
      error.value = "正在维护本地数据，请稍后重试";
      return undefined;
    }
    saving.value = true;
    error.value = "";
    try {
      const out = await fn();
      await load();
      return out;
    } catch (e) {
      error.value = message(e);
      return undefined;
    } finally {
      saving.value = false;
    }
  }
  function command(t: Task) {
    const root = taskMap.value.get(t.rootId);
    return {
      commandId: crypto.randomUUID(),
      id: t.id,
      rootId: t.rootId,
      expectedVersion: root?.version || t.version,
    };
  }
  async function complete(t: Task) {
    return run(() =>
      api("Complete", { ...command(t), completed: t.status !== "completed" }),
    );
  }
  async function create(
    title: string,
    parent?: Task,
    plannedDate?: string | null,
    afterId?: string,
    capture?: CaptureSave,
  ) {
    const root = parent ? taskMap.value.get(parent.rootId) : undefined;
    return run(() =>
      api<Task[]>("Create", {
        commandId: crypto.randomUUID(),
        title,
        afterId,
        date:
          plannedDate !== undefined
            ? plannedDate
            : view.value === "inbox"
              ? boot.value?.today || date.value
              : view.value === "pending"
                ? boot.value?.today || date.value
                : date.value,
        color: "none",
        postpone: "inherit",
        unscheduled: !parent && plannedDate === null,
        description: parent ? "" : capture?.description || "",
        captureTags: capture?.tags,
        details:
          capture?.sourceUrl || (parent && capture?.description)
            ? {
                sourceUrl: capture?.sourceUrl || "",
                description: capture?.description || "",
              }
            : undefined,
        alarm:
          !parent && capture?.fireAt
            ? { kind: "once", fireAt: capture.fireAt }
            : undefined,
        parentId: parent?.id || null,
        rootId: parent?.rootId || "",
        expectedVersion: root?.version || "",
      }),
    );
  }
  async function move(t: Task, date: string | null) {
    if (
      !date &&
      t.remindAt &&
      !(await confirmAction("移入收集箱将取消未发送的提醒。继续？"))
    )
      return;
    return run(() =>
      api<Task[]>("Move", { ...command(t), date, allowDailyMove: true }),
    );
  }
  async function dropProjected(id: string, projection: TaskProjection) {
    const source = taskMap.value.get(id);
    if (!source || source.status !== "pending") return;
    const parentId = projection.parentId;
    if (projection.siblings && parentId) {
      const ids = projection.siblings;
      if (!ids.includes(id) || ids.some((key) => !selected.value.includes(key)))
        return;
      const preview = siblingPreview(ids, parentId, taskMap.value);
      if (!preview.message) return inform(preview.error || "请检查任务层级");
      const revision = snapshot.value.revision;
      if (!(await confirmAction(preview.message))) return;
      const moved = await run(async () => {
        await api("MoveSiblings", ids, parentId, "", revision);
        return true;
      });
      if (moved) {
        selected.value = [];
        await nextTick();
        document.dispatchEvent(
          new CustomEvent("todo:reveal-task", { detail: parentId }),
        );
        inform("已移动 " + ids.length + " 项");
      }
      return moved;
    }
    const allPeers = snapshot.value.tasks
      .filter((t) =>
        parentId
          ? t.parentId === parentId
          : !t.parentId && t.status !== "skipped",
      )
      .filter((t) => t.id !== id)
      .sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
    const completedBottom = boot.value?.settings.completedBottom === "true";
    const peers = completedBottom
      ? allPeers.filter((t) => t.status !== "completed")
      : allPeers;
    const target = peers.findIndex((t) => t.id === projection.targetId);
    if (
      projection.targetId &&
      target < 0 &&
      !allPeers.some((t) => t.id === projection.targetId)
    ) {
      error.value = "目标任务已变化，请重新拖动";
      return;
    }
    const beforeId =
      projection.targetId && target >= 0
        ? projection.after
          ? peers[target + 1]?.id || ""
          : projection.targetId
        : "";
    if (parentId) {
      if (
        !source.parentId &&
        (source.remindAt || source.description) &&
        !(await confirmAction(
          "作为子任务后将继承目标任务的日期与提醒。原描述会追加到目标根任务的描述，仅移动当天任务。继续？",
        ))
      )
        return;
      const out = await run(() =>
        api(
          "Nest",
          {
            ...command(source),
            parentId,
            beforeId,
            targetVersion: taskMap.value.get(
              taskMap.value.get(parentId)?.rootId || parentId,
            )?.version,
          },
          snapshot.value.revision,
        ),
      );
      if (out) {
        await nextTick();
        document.dispatchEvent(
          new CustomEvent("todo:reveal-task", { detail: parentId }),
        );
      }
      return out;
    }
    if (source.parentId)
      return run(() =>
        api(
          "Promote",
          { ...command(source), beforeId },
          snapshot.value.revision,
        ),
      );
    const before = beforeId ? taskMap.value.get(beforeId) : undefined;
    return reorderRoot(source, before, false);
  }
  async function reorderRoot(source: Task, target?: Task, after = false) {
    if (
      source.status !== "pending" ||
      source.parentId ||
      sortMode.value !== "manual"
    )
      return;
    const peers = snapshot.value.tasks
      .filter((t) => !t.parentId && t.status !== "skipped")
      .sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
    const ids = peers.filter((t) => t.id !== source.id).map((t) => t.id);
    if (target && !ids.includes(target.id)) return;
    const lastPending = [...peers]
      .reverse()
      .find(
        (t) =>
          t.id !== source.id &&
          t.status === "pending" &&
          roots.value.some((r) => r.id === t.id),
      );
    const at = target
      ? ids.indexOf(target.id) + (after ? 1 : 0)
      : lastPending
        ? ids.indexOf(lastPending.id) + 1
        : ids.length;
    ids.splice(at, 0, source.id);
    return run(() => api("Reorder", ids, snapshot.value.revision));
  }
  async function remove(t: Task) {
    return run(() => api("Delete", command(t)));
  }
  async function setting(key: string, value: string) {
    await run(() => api("Settings", { [key]: value }));
    await metadata();
  }
  const subscriptions: (() => void)[] = [];
  onScopeDispose(() => {
    clearTimeout(refreshTimer);
    clearTimeout(filterTimer);
    subscriptions.forEach((stop) => stop());
  });
  async function refreshExpansion() {
    const queue = expansionQueue;
    await queue;
    if (boot.value?.startupError) return;
    const states = await api<Record<string, boolean>>("TaskExpansion");
    if (queue === expansionQueue) expansion.value = states;
  }
  async function init() {
    try {
      await metadata();
      expansion.value = boot.value?.startupError
        ? {}
        : await api<Record<string, boolean>>("TaskExpansion");
      await load();
      subscriptions.push(
        await listen("todo:changed", () => {
          clearTimeout(refreshTimer);
          refreshTimer = setTimeout(async () => {
            try {
              if (
                document.hidden ||
                !(await api<boolean>("WindowVisible", key))
              )
                return;
              await Promise.all([load(), refreshExpansion(), metadata()]);
            } catch (e) {
              error.value = message(e);
            }
          }, 100);
        }),
      );
      subscriptions.push(
        await listen("todo:error", (e) => (error.value = String(e))),
      );
      subscriptions.push(
        await listen("todo:maintenance", (v) => (maintenance.value = !!v)),
      );
    } catch (e) {
      error.value = message(e);
      loading.value = false;
    }
  }
  return {
    searchText,
    tagMode,
    excludeTags,
    scheduleFilter,
    waitingFilter,
    showAll,
    tags,
    filterTags,
    setTagFilters,
    key,
    date,
    view,
    end,
    limit,
    snapshot,
    boot,
    error,
    maintenance,
    requestNotifications,
    toast,
    loading,
    saving,
    selected,
    activeTask,
    titleEditing,
    hideCompleted,
    showRecurring,
    setFilter,
    reorderRoot,

    sortMode,
    expandDepth,
    depthPreview,
    setExpandDepth,
    isExpanded,
    saveExpansion,
    resetExpansion,
    dropProjected,
    query,
    trees,
    origin,
    taskDepth,
    roots,
    taskMap,
    load,
    metadata,
    refreshExpansion,
    run,
    inform,
    command,
    complete,
    create,
    move,
    remove,
    setting,
    init,
  };
});
