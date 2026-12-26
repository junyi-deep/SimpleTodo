import { describe, it, expect } from "vitest";
import { siblingPreview, siblingSelection } from "./siblingMove";
import type { Task } from "../api/types";
const items = (source: [string, string | null, string?][]) =>
  new Map(
    source.map(([id, parentId, status], i) => [
      id,
      {
        id,
        title: id,
        parentId,
        order: i,
        status: status || "pending",
      } as Task,
    ]),
  );
describe("sibling drag", () => {
  const tasks = items([
    ["源", null],
    ["甲", "源"],
    ["乙", "源"],
    ["后代", "甲"],
    ["已完成", "源", "completed"],
    ["目标", null],
    ["二", "目标"],
    ["三", "二"],
    ["四", "三"],
  ]);
  it("shows the complete impact in sibling order, including collapsed descendants", () => {
    expect(siblingPreview(["乙", "甲"], "目标", tasks).message).toContain(
      "甲、乙」共 2 项及 1 个子项",
    );
    expect(siblingPreview(["甲", "乙"], "四", tasks).error).toContain(
      "超过 5 层",
    );
    expect(siblingPreview(["甲", "乙"], "后代", tasks).error).toContain(
      "自身或后代",
    );
  });
  it("rejects mixed groups, missing or completed items", () => {
    for (const ids of [
      ["甲", "已完成"],
      ["甲", "目标"],
      ["甲", "甲"],
      ["甲", "缺失"],
    ])
      expect(siblingSelection(ids, tasks)).toBeTruthy();
  });
});
