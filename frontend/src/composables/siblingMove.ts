import type { Task } from "../api/types";

export function siblingSelection(ids: string[], tasks: Map<string, Task>) {
  const selected = ids.map((id) => tasks.get(id));
  if (selected.length > 200) return "一次最多移动 200 项";
  if (
    selected.length < 2 ||
    new Set(ids).size !== ids.length ||
    selected.some(
      (t) =>
        !t || t.parentId !== selected[0]?.parentId || t.status !== "pending",
    )
  )
    return "一起移动时请选择同一父级下的未完成任务";
  return "";
}

// Includes descendants in collapsed branches. The backend repeats these
// checks against its full tree and the revision in the confirmation preview.
export function siblingPreview(
  ids: string[],
  parentId: string,
  tasks: Map<string, Task>,
) {
  const error = siblingSelection(ids, tasks);
  if (error) return { error };
  const parent = tasks.get(parentId);
  if (!parent || parent.status !== "pending")
    return { error: "请拖到未完成的父任务上" };
  const seen = new Set(ids);
  let depth = 0;
  for (
    let node: Task | undefined = parent;
    node;
    node = node.parentId ? tasks.get(node.parentId) : undefined
  ) {
    if (seen.has(node.id)) return { error: "不能移入自身或后代" };
    seen.add(node.id);
    depth++;
  }
  if (tasks.get(ids[0])?.parentId === parentId)
    return { error: "请选择其他父任务" };
  const children = new Map<string, Task[]>();
  for (const task of tasks.values()) {
    if (!task.parentId) continue;
    if (!children.has(task.parentId)) children.set(task.parentId, []);
    children.get(task.parentId)!.push(task);
  }
  let count = 0;
  function height(id: string): number {
    count++;
    return (
      1 + Math.max(0, ...(children.get(id) || []).map((t) => height(t.id)))
    );
  }
  const max = Math.max(...ids.map(height)) + depth;
  if (max > 5)
    return {
      error: "移动后将达到第 " + max + " 层，超过 5 层上限。请改选上层任务",
    };
  const ordered = ids
    .map((id) => tasks.get(id)!)
    .sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
  const name = (t: Task) =>
    t.title.length > 24 ? t.title.slice(0, 24) + "…" : t.title;
  const heads =
    ordered.slice(0, 3).map(name).join("、") +
    (ordered.length > 3 ? " 等" : "");
  return {
    message:
      "将「" +
      heads +
      "」共 " +
      ids.length +
      " 项" +
      (count > ids.length ? "及 " + (count - ids.length) + " 个子项" : "") +
      "，按原顺序移到「" +
      name(parent) +
      "」下？" +
      (!ordered[0].parentId
        ? "主任务将跟随新父任务排期，原独立提醒将取消，后续计划将停止。"
        : ""),
  };
}
