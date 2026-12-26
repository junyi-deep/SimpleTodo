import { describe, it, expect } from "vitest";
import { preset, selectedLines, duration } from "./review";
describe("复盘区间", () => {
  it("未结束的季度与年度只计到当日", () => {
    expect(preset("本季度", "2028-05-30")).toEqual({
      from: "2028-04-01",
      until: "2028-05-30",
    });
    expect(preset("本年", "2028-02-29")).toEqual({
      from: "2028-01-01",
      until: "2028-02-29",
    });
    expect(preset("上季度", "2028-01-01")).toEqual({
      from: "2027-10-01",
      until: "2027-12-31",
    });
    expect(preset("去年", "2029-02-28")).toEqual({
      from: "2028-01-01",
      until: "2028-12-31",
    });
  });
  it("周一至今天，星期日保持在当周", () => {
    expect(preset("本周", "2026-12-27")).toEqual({
      from: "2026-12-21",
      until: "2026-12-27",
    });
    expect(preset("上周", "2026-12-28")).toEqual({
      from: "2026-12-21",
      until: "2026-12-27",
    });
    expect(preset("近30天", "2026-01-01")).toEqual({
      from: "2025-12-03",
      until: "2026-01-01",
    });
  });
  it("只转换实际选中的行，结束换行不多选一行", () => {
    const text = "📘\n- 甲\n  - 乙\n- 丙";
    expect(
      selectedLines(text, text.indexOf("-"), text.indexOf("- 丙")),
    ).toEqual({ first: 1, last: 2 });
    expect(duration(-3900)).toBe("−1时5分");
  });
});
