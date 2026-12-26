export const previewMode =
  new URLSearchParams(location.search).get("preview") === "1";
import { requestConfirmation } from "../composables/confirmation";
export const confirmAction = requestConfirmation;
// Capture the local revision before dispatch. A refresh from another window
// must never retarget the keyboard undo shortcut at somebody else's change.
const reversible = new Set([
  "Delete",
  "Complete",
  "CommitBatch",
  "Nest",
  "Promote",
  "Reparent",
  "Reorder",
  "MoveSiblings",
]);
let prepareUndo: (() => () => void) | undefined;
export function observeUndo(prepare: () => () => void) {
  prepareUndo = prepare;
  return () => {
    if (prepareUndo === prepare) prepareUndo = undefined;
  };
}
export async function api<T = void>(
  method: string,
  ...args: unknown[]
): Promise<T> {
  const remember =
    reversible.has(method) || (method === "BulkEdit" && args[1] === true)
      ? prepareUndo?.()
      : undefined;
  const result = await invoke<T>(method, ...args);
  remember?.();
  return result;
}

async function invoke<T = void>(
  method: string,
  ...args: unknown[]
): Promise<T> {
  if (previewMode) {
    if (
      [
        "SetView",
        "WindowAction",
        "SetEdgeBusy",
        "SetEdgeEditing",
        "SetEdgeMenuBusy",
        "SetEdgeModalBusy",
        "SetConfirmationBusy",
      ].includes(method)
    )
      return undefined as T;
    if (method === "ShowWindow") {
      window.open(`${location.origin}/?preview=1&window=${args[0]}`, "_blank");
      return undefined as T;
    }
    if (method === "ClipboardWrite") {
      await navigator.clipboard.writeText(String(args[0]));
      return undefined as T;
    }
    if (method === "ClipboardRead")
      return (await navigator.clipboard.readText()) as T;
    const r = await fetch(`http://127.0.0.1:9246/api/${method}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(args),
    });
    const body = await r.json();
    if (!r.ok) throw new Error(body.error || "操作失败");
    return body as T;
  }
  if (method === "WindowAction") {
    method = "WindowActionFor";
    args = [
      new URLSearchParams(location.search).get("window") || "main",
      ...args,
    ];
  }
  const { Call } = await import("@wailsio/runtime");
  return Call.ByName(`main.TodoService.${method}`, ...args);
}
export async function listen(
  name: string,
  fn: (data: any) => void,
): Promise<() => void> {
  if (previewMode) return () => {};
  const { Events } = await import("@wailsio/runtime");
  return Events.On(name, (e) => fn(e.data));
}
