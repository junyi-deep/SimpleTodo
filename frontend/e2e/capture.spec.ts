import { test, expect } from "@playwright/test";
import { call, root, row, unique } from "./helpers";
import { shiftDay } from "../src/api/types";
test.beforeEach(async ({ request }) => {
  const preview = await call(
    request,
    "PreviewImport",
    JSON.stringify({ formatVersion: 1, tasks: [] }),
    "json",
    null,
    true,
  );
  await call(request, "CommitImport", preview.token);
  await call(request, "Settings", {
    autoPostpone: "false",
    notificationPrompted: "true",
    animation: "false",
    dayShowCompleted: "true",
  });
});
test("录入识别可逐项取消，创建时一次写入日期、标签和单次提醒", async ({
  page,
  request,
}) => {
  const today = (await call(request, "Boot")).today;
  const next = shiftDay(today, 1);
  await page.goto("/?preview=1");
  await page.getByLabel("新增待办", { exact: true }).click();
  const input = page.getByLabel("新待办标题", { exact: true });
  const text = "明天 15点 报销 #重要 #差旅";
  await input.fill(text);
  await expect(page.getByLabel("取消提醒 15:00")).toBeVisible();
  await page.getByLabel("取消标签 重要").click();
  await expect(input).toHaveValue(text);
  await input.press("Enter");
  await expect(input).toHaveCount(0);
  const result = await call(request, "Query", { view: "day", date: next });
  expect(result.tasks).toHaveLength(1);
  expect(result.tasks[0].title).toEqual("报销 #重要");
  expect(result.tasks[0].alarm).toMatchObject({
    kind: "once",
    fireAt: new Date(next + "T15:00").getTime(),
  });
  const tag = (await call(request, "Tags")).find((t: any) => t.name === "差旅");
  expect(result.tasks[0].tagIds).toEqual([tag.id]);
});
test("切换未排期、保存自定义预设、再次录入套用与编辑", async ({
  request,
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 650 });
  await page.goto("/?preview=1");
  await page.getByLabel("新增待办", { exact: true }).click();
  const input = page.getByLabel("新待办标题", { exact: true });
  await input.fill("待整理的想法");
  await page.locator(".capture-tools button.where").click();
  await page.getByRole("button", { name: "未排期", exact: true }).click();
  await page.getByLabel("录入标签", { exact: true }).fill("采买");
  await page.getByLabel("录入标签", { exact: true }).press("Enter");
  const name = unique("生活");
  await page.getByLabel("录入预设名称").fill(name);
  await page.getByRole("button", { name: "存为预设", exact: true }).click();
  await expect(page.getByText("已保存录入预设")).toBeVisible();
  await page.screenshot({ path: "../.impeccable/review/time-capture.png" });
  await page.getByRole("button", { name: "继续输入" }).click();
  await expect(input).toBeFocused();
  await input.press("Enter");
  await expect(input).toHaveCount(0);
  const snap = await call(request, "Query", { view: "inbox" });
  expect(snap.tasks[0]).toMatchObject({ title: "待整理的想法", date: null });
  await page.getByLabel("新增待办", { exact: true }).click();
  await input.fill("第二件事");
  await page.locator(".capture-tools button.where").click();
  await page.getByRole("button", { name, exact: true }).click();
  await expect(page.getByLabel("取消标签 采买")).toBeVisible();
  await page.locator(".capture-tools button.where").click();
  await page
    .locator(".capture-options")
    .getByRole("button", { name: "今天", exact: true })
    .click();
  await page.getByRole("button", { name: "继续输入" }).click();
  await input.press("Enter");
  await expect(row(page, "第二件事")).toBeVisible();
});
test("同日相似标题允许查看原任务或继续保存", async ({ request, page }) => {
  const first = await root(request, "汇总 A，B！");
  await page.goto("/?preview=1");
  await page.getByLabel("新增待办", { exact: true }).click();
  const input = page.getByLabel("新待办标题", { exact: true });
  await input.fill("汇总ab");
  await page.getByRole("button", { name: "打开已有" }).click();
  await expect(input).toHaveCount(0);
  await expect(page.locator('[data-node="' + first.id + '"]')).toBeFocused();
  await page.getByLabel("新增待办", { exact: true }).click();
  await input.fill("汇总ab");
  await page.getByRole("button", { name: "仍然新增" }).click();
  await expect(row(page, "汇总ab")).toBeVisible();
});
test("系统快速记录保留选中文字、来源和编辑位置，取消不会新增", async ({
  request,
  page,
}) => {
  await root(request, "原任务");
  await page.goto("/?preview=1");
  await page.getByRole("button", { name: "原任务", exact: true }).click();
  const old = page.getByLabel("编辑任务标题", { exact: true });
  await old.fill("未保存的草稿");
  await old.evaluate((el: HTMLTextAreaElement) => el.setSelectionRange(2, 4));
  const text = "选中文字\n明天 15点 #重要",
    sourceUrl = "https://example.com/plan";
  const quick = () =>
    page.evaluate(
      (payload) =>
        document.dispatchEvent(
          new CustomEvent("todo:quick-entry", { detail: payload }),
        ),
      { text, sourceUrl },
    );
  await quick();
  const title = page.getByLabel("快速记录标题");
  await expect(title).toHaveValue("选中文字");
  await title.press("Escape");
  await expect(old).toBeFocused();
  await expect(old).toHaveValue("未保存的草稿");
  await quick();
  await title.press("Enter");
  await expect(old).toBeFocused();
  expect(
    await old.evaluate((el: HTMLTextAreaElement) => [
      el.selectionStart,
      el.selectionEnd,
    ]),
  ).toEqual([2, 4]);
  const rows = (await call(request, "Query", { view: "all" })).tasks;
  expect(rows).toHaveLength(2);
  expect(rows.find((r: any) => r.title === "选中文字")).toMatchObject({
    description: text,
    details: { sourceUrl },
  });
  await old.press("Escape");
  await expect(row(page, "原任务")).toBeVisible();
});
