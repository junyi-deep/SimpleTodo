import { ref, nextTick, onUnmounted } from "vue";
import { api, listen, previewMode } from "../api";
import type { CaptureInput } from "./capture";
import { useTodo } from "../stores/todo";

export function useQuickEntry() {
  const s = useTodo(),
    payload = ref<CaptureInput>();
  let restore: (() => void) | undefined;
  function show(value: CaptureInput) {
    if (payload.value) return;
    const focus = document.activeElement as HTMLElement | null;
    const input =
      focus instanceof HTMLInputElement || focus instanceof HTMLTextAreaElement
        ? focus
        : undefined;
    const first = input?.selectionStart,
      last = input?.selectionEnd;
    const scrollers = Array.from(
      document.querySelectorAll<HTMLElement>(".task-list,[data-node]"),
    ).filter((n) => n.scrollTop || n.scrollLeft);
    for (let parent = focus; parent; parent = parent.parentElement) {
      if (parent.scrollTop || parent.scrollLeft) scrollers.push(parent);
    }
    const positions = scrollers.map((n) => ({
      n,
      x: n.scrollLeft,
      y: n.scrollTop,
    }));
    restore = () => {
      if (focus?.isConnected) {
        focus.focus({ preventScroll: true });
        if (input && first != null && last != null)
          input.setSelectionRange(first, last);
      }
      for (const { n, x, y } of positions)
        if (n.isConnected) n.scrollTo({ left: x, top: y, behavior: "instant" });
    };
    payload.value = value;
  }
  const preview = (e: Event) =>
    show((e as CustomEvent<CaptureInput>).detail || {});
  async function register() {
    if (s.key !== "main") return () => {};
    if (previewMode) {
      document.addEventListener("todo:quick-entry", preview);
      return () => document.removeEventListener("todo:quick-entry", preview);
    }
    const receive = async () => {
      try {
        const next = await api<CaptureInput | null>("TakeQuick");
        if (next) show(next);
      } catch (e) {
        s.error = String(e);
        await api("FinishQuick");
      }
    };
    const stop = await listen("todo:quick-entry", receive);
    await receive();
    return stop;
  }
  async function finish(existingID?: string) {
    payload.value = undefined;
    await nextTick();
    restore?.();
    restore = undefined;
    if (!previewMode) await api(existingID ? "KeepQuickOpen" : "FinishQuick");
    if (existingID)
      document.dispatchEvent(
        new CustomEvent("todo:locate-task", { detail: existingID }),
      );
  }
  onUnmounted(() => {
    if (payload.value && !previewMode) void api("FinishQuick");
  });
  return { quickEntry: payload, finishQuick: finish, listenQuick: register };
}
