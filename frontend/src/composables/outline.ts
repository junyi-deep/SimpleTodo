export type OutlineLine = {
  title: string;
  depth: number;
  checked: boolean;
  done: boolean;
};
export function outline(text: string, limit = 4): OutlineLine[] {
  const lines: OutlineLine[] = [];
  for (const row of text.split(/\r?\n/)) {
    const content = row.trim();
    if (!content) continue;
    const indent = row.match(/^[ \t]*/)?.[0].replace(/\t/g, "  ").length || 0;
    const raw = content.replace(/^(?:[-*•]|\d+[.)、．]|[（(]\d+[）)])\s+/u, "");
    const title = raw.replace(/^\[[ xX]\]\s+/, "").trim();
    if (!title) continue;
    lines.push({
      title,
      depth: Math.min(
        limit,
        lines.length ? lines[lines.length - 1].depth + 1 : 0,
        Math.ceil(indent / 2),
      ),
      checked: true,
      done: /^\[[xX]\]\s+/.test(raw),
    });
  }
  return lines;
}
export function selectedLines(lines: OutlineLine[]) {
  const selected: OutlineLine[] = [];
  for (const line of lines)
    if (line.checked)
      selected.push({
        ...line,
        depth: Math.min(
          line.depth,
          selected.length ? selected[selected.length - 1].depth + 1 : 0,
        ),
      });
  return selected;
}
export function asMarkdown(lines: OutlineLine[]) {
  return selectedLines(lines)
    .map(
      (l) =>
        "  ".repeat(l.depth) + "- [" + (l.done ? "x" : " ") + "] " + l.title,
    )
    .join("\n");
}
