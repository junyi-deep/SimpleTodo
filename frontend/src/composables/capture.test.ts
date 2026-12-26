import { describe, expect, it } from "vitest";
import {
  captureTitle,
  captureTokens,
  preset,
  readPreset,
  duplicateKey,
  selectedTitle,
} from "./capture";

describe("本地录入识别", () => {
  const today = "2028-02-28";
  it("识别明天下午、跨闰月，单独撤销时保留原文", () => {
    const text = "明天 下午3点半 报销 #重要 #项目A";
    const tokens = captureTokens(text, today);
    expect(tokens.map((t) => t.value)).toEqual([
      "2028-02-29",
      "15:30",
      "重要",
      "项目A",
    ]);
    expect(captureTitle(text, tokens)).toBe("报销");
    expect(captureTitle(text, tokens.slice(1))).toBe("明天 报销");
    expect(
      captureTitle(
        text,
        tokens.filter((t) => t.kind !== "tag"),
      ),
    ).toBe("报销 #重要 #项目A");
    expect(captureTitle(text, [])).toBe(text);
  });
  it("只读取独立词组，保留地址、无效日期以及歧义时间", () => {
    expect(
      captureTokens(
        "https://a.example/#hello 今天是 2027-02-29 明天再说 28:99",
        today,
      ),
    ).toHaveLength(0);
    expect(
      captureTokens("下周二 09:10 10点 讨论", today).map((t) => t.value),
    ).toEqual(["2028-03-07"]);
    expect(
      captureTokens("明天 15点 报销 #重要", today, true).map((t) => t.value),
    ).toEqual(["重要"]);
    expect(captureTitle("今天", captureTokens("今天", today))).toBe("今天");
  });
  it("预设仅保存相对日期、时间、标签，未排期不带提醒", () => {
    const data = JSON.stringify(
      preset({ date: "2028-03-01", clock: "15:30", tags: ["重要"] }, today),
    );
    expect(readPreset(data, "2029-12-31")).toEqual({
      date: "2030-01-02",
      clock: "15:30",
      tags: ["重要"],
    });
    expect(preset({ date: null, clock: "12:00", tags: [] }, today)).toEqual({
      offset: null,
      clock: "",
      tags: [],
    });
    expect(() =>
      readPreset('{"offset":1,"clock":"99:99","tags":[]}', today),
    ).toThrow();
  });
  it("相似标题忽略常见标点及全半角，选区保留首行", () => {
    expect(duplicateKey("开会 Ａ，B！")).toBe(duplicateKey("开会ab"));
    expect(selectedTitle(" 测试\n第二行")).toBe("测试");
    expect(Array.from(selectedTitle("👍".repeat(200)))).toHaveLength(160);
  });
});
