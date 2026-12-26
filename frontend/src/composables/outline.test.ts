import { expect, it } from "vitest";
import { asMarkdown, outline, selectedLines } from "./outline";
it("normalizes mixed input and promotions without reparenting across a gap", () => {
  const lines = outline(
    "1. 发布\n\n\t- [x] 文档\n       2、 介绍\n3) 回顾\n\t明年",
  );
  expect(asMarkdown(lines)).toBe(
    "- [ ] 发布\n  - [x] 文档\n    - [ ] 介绍\n- [ ] 回顾\n  - [ ] 明年",
  );
  lines[1].checked = false;
  expect(selectedLines(lines).map((l) => l.depth)).toEqual([0, 1, 0, 1]);
  expect(outline("第一步\n    第二步", 0)[1].depth).toBe(0);
});
