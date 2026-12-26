import { test, expect } from "@playwright/test";
import { call, root, row, select, unique } from "./helpers";
test.beforeEach(async ({ request, page }) => {
  const p = await call(
    request,
    "PreviewImport",
    JSON.stringify({ formatVersion: 1, tasks: [] }),
    "json",
    null,
    true,
  );
  await call(request, "CommitImport", p.token);
  await call(request, "Settings", {
    theme: "light",
    animation: "false",
    autoPostpone: "false",
    dayShowCompleted: "true",
    inboxShowCompleted: "false",
    dayFilterTags: "[]",
    inboxFilterTags: "[]",
  });
  await call(request, "SaveTags", [
    { id: "important", name: "重要", order: 0 },
    { id: "urgent", name: "紧急", order: 1 },
  ]);
  await page.setViewportSize({ width: 400, height: 720 });
});
test("批量标签保留部分选择，批量改期兼容窄窗", async ({ request, page }) => {
  const a = await root(request, "核对交付材料"),
    b = await root(request, "收集客户反馈");
  await call(
    request,
    "SetTaskTags",
    {
      commandId: crypto.randomUUID(),
      id: a.id,
      rootId: a.id,
      expectedVersion: a.version,
    },
    ["important"],
  );
  await page.goto("/?preview=1");
  await page.getByLabel("选择", { exact: true }).click();
  const check = async () => {
    for (const t of [a, b])
      await page
        .getByRole("checkbox", { name: "选择 " + t.title, exact: true })
        .check();
  };
  await check();
  await page.getByRole("button", { name: "批量设置标签" }).click();
  const modal = page.getByRole("dialog", { name: "批量设置标签" });
  await expect(modal.getByLabel("批量标签 重要")).toHaveJSProperty(
    "indeterminate",
    true,
  );
  await modal.getByLabel("批量标签 紧急").check();
  await expect(modal).toContainText("将修改 2 项");
  await page.screenshot({ path: "../.impeccable/review/review-bulk-tags.png" });
  await modal.getByRole("button", { name: "确认修改标签" }).click();
  await expect(modal).toHaveCount(0);
  expect((await call(request, "ReadTree", a.id))[0].tagIds).toEqual([
    "important",
    "urgent",
  ]);
  expect((await call(request, "ReadTree", b.id))[0].tagIds).toEqual(["urgent"]);
  await check();
  await page.getByRole("button", { name: "批量改期" }).click();
  const date = page.getByRole("dialog", { name: "批量改期" });
  await date.getByRole("button", { name: "按天平移" }).click();
  await date.getByLabel("平移天数").fill("2");
  await expect(date).toContainText("将修改 2 项");
  await page.screenshot({ path: "../.impeccable/review/review-bulk-date.png" });
  await date.getByRole("button", { name: "确认改期" }).click();
  await expect(row(page, a.title)).toHaveCount(0);
  await expect(row(page, b.title)).toHaveCount(0);
});
test("筛选视图固定、重新应用相对日期和标签", async ({ request, page }) => {
  const a = await root(request, "日常维护"),
    b = await root(request, "整理资料");
  await call(
    request,
    "SetTaskTags",
    {
      commandId: crypto.randomUUID(),
      id: a.id,
      rootId: a.id,
      expectedVersion: a.version,
    },
    ["important"],
  );
  const name = unique("本周到期");
  await page.goto("/?preview=1");
  const toggle = page.getByLabel("过滤显示", { exact: true });
  await toggle.click();
  await select(page, "按计划筛选", "本周到期");
  const menu = page.getByRole("group", { name: "任务显示过滤" });
  await menu.getByRole("checkbox", { name: "重要", exact: true }).check();
  await expect(row(page, b.title)).toHaveCount(0);
  await menu.getByLabel("保存当前筛选为视图").click();
  await menu.getByLabel("视图名称").fill(name);
  await menu.getByLabel("保存并固定筛选").click();
  await expect(menu.getByLabel("取消固定 " + name)).toBeVisible();
  await page.screenshot({ path: "../.impeccable/review/review-saved.png" });
  await menu.getByRole("checkbox", { name: "重要", exact: true }).uncheck();
  await expect(row(page, b.title)).toBeVisible();
  await page.reload();
  await toggle.click();
  await menu.getByText(name, { exact: true }).click();
  await expect(menu).toHaveCount(0);
  await expect(row(page, a.title)).toBeVisible();
  await expect(row(page, b.title)).toHaveCount(0);
  await toggle.click();
  await expect(
    menu.getByRole("combobox", { name: "按计划筛选" }),
  ).toContainText("本周到期");
});
test("标签合并预览、统计及关联任务入口", async ({ request, page }) => {
  const a = await root(request, "制作报告附录");
  await call(
    request,
    "SetTaskTags",
    {
      commandId: crypto.randomUUID(),
      id: a.id,
      rootId: a.id,
      expectedVersion: a.version,
    },
    ["important"],
  );
  await page.goto("/?preview=1");
  await page.getByLabel("打开设置", { exact: true }).click();
  await page.getByRole("button", { name: "标签", exact: true }).click();
  await page.getByLabel("查看 重要 的关联任务").click();
  await page.locator(".tag-result").filter({ hasText: a.title }).click();
  await expect(page.getByRole("dialog", { name: "任务详情" })).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByLabel("合并标签 重要").click();
  await select(page, "合并到标签", "紧急");
  await expect(page.locator(".tag-box")).toContainText("影响 1 项任务");
  await page.screenshot({ path: "../.impeccable/review/review-merge.png" });
  await page.getByRole("button", { name: "确认合并" }).click();
  await expect(page.getByLabel("合并标签 重要")).toHaveCount(0);
  expect((await call(request, "ReadTree", a.id))[0].tagIds).toEqual(["urgent"]);
});
test("标签目录并发保护，保留其他窗口新增的项目", async ({ request, page }) => {
  await page.goto("/?preview=1&window=settings");
  await page.getByRole("button", { name: "标签", exact: true }).click();
  const field = page.getByLabel("标签名称 1", { exact: true });
  await field.fill("草拟改名");
  const tags = await call(request, "Tags");
  await call(request, "SaveTags", [
    ...tags,
    { id: "external", name: "另一个窗口", order: 2 },
  ]);
  await page
    .getByRole("button", { name: "保存标签与顺序", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "重新加载标签" }),
  ).toBeVisible();
  await expect(field).toHaveValue("草拟改名");
  expect((await call(request, "Tags")).map((t: any) => t.name)).toEqual([
    "重要",
    "紧急",
    "另一个窗口",
  ]);
});
