import "../styles/control-tips.css";

// Delegation keeps the cost independent of list size. Observe only the current
// control so labels also follow recycled rows and changing toggle states.
const selector = [
  "button",
  "summary",
  "[role=button]",
  "[role=menuitem]",
  "[role=combobox]",
  "[role=option]",
  "[data-tip]",
  ".drag-handle",
  "[tabindex][title]",
  "a[href]",
].join(",");

function clean(text?: string | null) {
  return (text || "").trim().replace(/\s+/g, " ");
}
function label(element: Element, originalTitle: string) {
  const described = element
    .getAttribute("aria-labelledby")
    ?.split(/\s+/)
    .map((id) => document.getElementById(id)?.textContent || "")
    .join(" ");
  const text =
    clean(element.getAttribute("data-tip")) ||
    clean(originalTitle) ||
    clean(element.getAttribute("aria-label")) ||
    clean(described) ||
    clean(element.textContent);
  const keys = clean(element.getAttribute("aria-keyshortcuts"))
    .replace(/Control/g, "Ctrl")
    .replace(/Meta/g, "⌘")
    .replace(/Shift/g, "⇧")
    .replace(/\+/g, " ");
  return keys && !element.querySelector("kbd") ? text + " · " + keys : text;
}
function toggleDescription(el: Element, id: string, show: boolean) {
  const ids = new Set(
    el.getAttribute("aria-describedby")?.split(/\s+/).filter(Boolean),
  );
  if (show) ids.add(id);
  else ids.delete(id);
  if (ids.size) el.setAttribute("aria-describedby", [...ids].join(" "));
  else el.removeAttribute("aria-describedby");
}

export function installTooltips() {
  const bubble = document.createElement("div");
  bubble.id = "control-tip";
  bubble.className = "control-tip";
  bubble.setAttribute("role", "tooltip");
  const topLayer = typeof bubble.showPopover === "function";
  if (topLayer) bubble.setAttribute("popover", "manual");
  bubble.hidden = true;
  let current: Element | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let keyboard = false;
  let title = "";
  let temporaryName = "";
  let focusFrame = 0;

  function hide() {
    clearTimeout(timer);
    observer.disconnect();
    if (current) {
      if (title && !current.hasAttribute("title"))
        current.setAttribute("title", title);
      if (temporaryName && current.getAttribute("aria-label") === temporaryName)
        current.removeAttribute("aria-label");
      toggleDescription(current, bubble.id, false);
    }
    temporaryName = "";
    title = "";
    current = undefined;
    if (topLayer && bubble.isConnected && bubble.matches(":popover-open"))
      bubble.hidePopover();
    bubble.remove();
    bubble.hidden = true;
  }
  function place() {
    if (
      !current?.isConnected ||
      !current.getClientRects().length ||
      getComputedStyle(current).visibility === "hidden"
    )
      return hide();
    const text = label(current, title);
    if (!text) return hide();
    if (bubble.textContent !== text) bubble.textContent = text;
    const r = current.getBoundingClientRect();
    const { width, height } = bubble.getBoundingClientRect();
    const below = r.bottom + 7;
    const top = below + height <= innerHeight - 6 ? below : r.top - 7 - height;
    bubble.style.top =
      Math.max(5, Math.min(top, innerHeight - height - 5)) + "px";
    bubble.style.left =
      Math.max(
        6,
        Math.min(r.left + (r.width - width) / 2, innerWidth - width - 6),
      ) + "px";
  }
  const observer = new MutationObserver(() => {
    if (!current?.isConnected) return hide();
    if (current.hasAttribute("title")) {
      title = current.getAttribute("title") || "";
      current.removeAttribute("title");
      if (
        temporaryName &&
        current.getAttribute("aria-label") === temporaryName
      ) {
        temporaryName = title;
        current.setAttribute("aria-label", title);
      }
    }
    if (!bubble.hidden) place();
  });
  function show(target: EventTarget | null, key: boolean) {
    const el = target instanceof Element ? target.closest(selector) : null;
    if (!el || el === current) return;
    hide();
    const nativeTitle = el.getAttribute("title") || "";
    const text = label(el, nativeTitle);
    if (
      !text ||
      (!nativeTitle &&
        !el.hasAttribute("data-tip") &&
        !el.hasAttribute("aria-keyshortcuts") &&
        !el.querySelector("svg") &&
        !el.matches(
          ".icon-button,.task-check,summary,[role=menuitem],[role=option],.drag-handle,[aria-label]:empty",
        ))
    )
      return;
    if (el.classList.contains("task-title") && el.scrollWidth <= el.clientWidth)
      return;
    current = el;
    title = nativeTitle;
    if (title) {
      // WebViews must not show an additional system title above the bubble.
      if (
        !el.hasAttribute("aria-label") &&
        !el.hasAttribute("aria-labelledby") &&
        !clean(el.textContent)
      ) {
        temporaryName = title;
        el.setAttribute("aria-label", title);
      }
      el.removeAttribute("title");
    }
    observer.observe(el, {
      attributes: true,
      attributeFilter: [
        "aria-label",
        "aria-keyshortcuts",
        "title",
        "data-tip",
        "hidden",
      ],
      childList: true,
      subtree: true,
      characterData: true,
    });
    for (let n = el.parentElement; n; n = n.parentElement)
      observer.observe(n, {
        childList: true,
        attributes: n.matches("dialog,[popover]"),
        ...(n.matches("dialog,[popover]")
          ? { attributeFilter: ["open", "hidden"] }
          : {}),
      });
    timer = setTimeout(
      () => {
        if (current !== el || !el.isConnected || !el.getClientRects().length)
          return hide();
        const root = el.closest("dialog[open]") || document.body;
        root.appendChild(bubble);
        bubble.hidden = false;
        if (topLayer) bubble.showPopover();
        toggleDescription(el, bubble.id, true);
        place();
      },
      key ? 65 : 230,
    );
  }

  function activeOption() {
    const focus = document.activeElement;
    const id = focus?.getAttribute("aria-activedescendant");
    const item = id && document.getElementById(id);
    if (item && item.getClientRects().length) show(item, true);
  }
  document.addEventListener(
    "pointerover",
    (e) => {
      if (e.pointerType === "mouse" && !e.buttons) show(e.target, false);
    },
    true,
  );
  document.addEventListener(
    "pointerout",
    (e) => {
      if (
        current &&
        (!(e.relatedTarget instanceof Node) ||
          !current.contains(e.relatedTarget))
      )
        hide();
    },
    true,
  );
  document.addEventListener(
    "keydown",
    (e) => {
      keyboard = true;
      cancelAnimationFrame(focusFrame);
      if (
        e.key === "Escape" ||
        e.key === "Tab" ||
        e.key === "Enter" ||
        e.key === " "
      )
        hide();
      if (["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key))
        focusFrame = requestAnimationFrame(activeOption);
    },
    true,
  );
  document.addEventListener(
    "pointerdown",
    () => {
      keyboard = false;
      cancelAnimationFrame(focusFrame);
      hide();
    },
    true,
  );
  document.addEventListener(
    "focusin",
    (e) => {
      if (keyboard) show(e.target, true);
    },
    true,
  );
  document.addEventListener("focusout", hide, true);
  document.addEventListener(
    "scroll",
    () => {
      // Focus may scroll a control into view before its delayed tip opens.
      if (
        keyboard &&
        bubble.hidden &&
        current &&
        (current === document.activeElement ||
          (current.id &&
            current.id ===
              document.activeElement?.getAttribute("aria-activedescendant")))
      ) {
        return;
      } else if (current) hide();
    },
    true,
  );
  window.addEventListener("blur", hide);
  window.addEventListener("resize", hide);
}
