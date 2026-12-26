import { test, expect } from "@playwright/test";
import { call, root, select } from "./helpers";

test.beforeEach(async ({ page, request }) => {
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
    animation: "false",
    dayFilterTags: "[]",
    autoPostpone: "false",
    expandDepth: "3",
  });
  await page.setViewportSize({ width: 406, height: 720 });
});

test("标题栏、菜单、动态任务、弹窗内的按钮都有自绘说明，窄窗不裁切", async ({
  page,
  request,
}) => {
  const item = await root(request, "任务气泡");
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/?preview=1");
  const control = page.getByRole("button", { name: "关闭窗口", exact: true });
  await control.hover();
  const tip = page.getByRole("tooltip");
  await expect(tip).toHaveText("关闭");
  await expect(control).toHaveAttribute("aria-describedby", "control-tip");
  expect(await control.getAttribute("title")).toBe(null);
  const r = (await tip.boundingBox())!;
  expect(r.x + r.width).toBeLessThanOrEqual(406);
  expect(r.y).toBeGreaterThanOrEqual(0);
  await page.keyboard.press("Escape");
  await expect(tip).toHaveCount(0);
  await expect(control).toHaveAttribute("title", "关闭");
  await page.getByLabel("工具菜单", { exact: true }).click();
  await page.getByRole("button", { name: "全局搜索", exact: true }).hover();
  await expect(tip).toHaveText(/全局搜索 · (⌘|Ctrl) ⇧ P/);
  await page.keyboard.press("Escape");
  const row = page.locator('[data-node="' + item.id + '"]');
  await row.hover();
  const date = row.getByLabel("调整任务时间", { exact: true });
  await date.hover();
  await expect(tip).toHaveText("调整任务时间");
  await date.click();
  await page.getByLabel("关闭时间设置").hover();
  await expect(page.locator("dialog #control-tip")).toHaveText("关闭时间设置");
  await page.keyboard.press("Escape");
  await expect(page.locator("dialog[open]")).toHaveCount(0);
  expect(errors).toEqual([]);
});
test("键盘可聚焦拖动按钮并排序，勾选框和折叠箭头显示操作提示", async ({
  page,
  request,
}) => {
  const a = await root(request, "顺序甲");
  const b = await root(request, "顺序乙");
  await call(request, "Create", {
    rootId: a.id,
    parentId: a.id,
    expectedVersion: a.version,
    title: "子步骤",
    commandId: crypto.randomUUID(),
  });
  await page.goto("/?preview=1");
  const row = page.locator('[data-node="' + a.id + '"]');
  await row.focus();
  await page.keyboard.press("Tab");
  const grip = row.locator(".drag-handle");
  await expect(grip).toBeFocused();
  await expect(page.getByRole("tooltip")).toContainText("同级排序");
  await page.keyboard.press("ArrowDown");
  await expect(page.locator(".task-row.root").first()).toHaveAttribute(
    "data-node",
    b.id,
  );
  await expect(grip).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.getByRole("tooltip")).toHaveText("折叠子任务");
  await page.keyboard.press("Enter");
  await expect(row.locator(".tree-toggle")).toHaveAttribute(
    "aria-expanded",
    "false",
  );
  await page.keyboard.press("Tab");
  await expect(page.getByRole("tooltip")).toHaveText("完成任务及所有后代");
});
test("组合框支持键盘候选提示，小甘特条只显示圆点并在气泡显示完整任务", async ({
  page,
  request,
}) => {
  const a = await root(request, "跨窗口检验交付材料");
  await page.setViewportSize({ width: 1000, height: 710 });
  await page.goto("/?preview=1&window=calendar");
  const trigger = page.getByRole("combobox", { name: "日历范围", exact: true });
  await trigger.click();
  await page.keyboard.press("ArrowDown");
  await expect(page.getByRole("tooltip")).toContainText("周视图");
  await page.keyboard.press("Escape");
  await select(page, "日历范围", "甘特图");
  const bar = page.locator(".gantt-bar").first();
  await expect(bar.locator("span")).toHaveCSS("font-size", "0px");
  await bar.hover();
  await expect(page.getByRole("tooltip")).toContainText(a.title);
  await expect(page.getByRole("tooltip")).toContainText("← →");
  await bar.press("Enter");
  await expect(page.getByRole("dialog", { name: "调整计划" })).toBeVisible();
});

test("专注、复盘、设置独立窗口的带文字图标也显示自绘提示", async ({ page }) => {
  await page.setViewportSize({ width: 1048, height: 756 });
  for (const [windowName, selector, expected] of [
    ["focus", '[aria-label="计时工具"] button', /专注时钟/],
    ["settings", '[aria-label="设置分类"] button', /打开.+设置/],
    ["review", '[aria-label="复盘菜单"] button', /任务统计/],
  ] as const) {
    await page.goto("/?preview=1&window=" + windowName);
    const button = page.locator(selector).first();
    await button.hover();
    await expect(page.getByRole("tooltip")).toHaveText(expected);
    await expect(button).toHaveAccessibleName(/.+/);
    const missing = await page
      .locator("button:visible,[role=button]:visible")
      .evaluateAll((buttons) =>
        buttons
          .filter(
            (x) =>
              x.querySelector("svg") || x.classList.contains("icon-button"),
          )
          .filter(
            (el) =>
              !(
                el.getAttribute("aria-label") ||
                el.getAttribute("aria-labelledby") ||
                el.textContent?.trim()
              ),
          )
          .map((el) => el.outerHTML.slice(0, 140)),
      );
    expect(missing).toEqual([]);
  }
});

test.describe("触屏直接操作", () => {
  test.use({ hasTouch: true });
  test("首次轻触打开菜单且不遗留文字气泡", async ({ page }) => {
    await page.goto("/?preview=1");
    await page.getByLabel("工具菜单", { exact: true }).tap();
    await expect(
      page.getByRole("button", { name: "全局搜索", exact: true }),
    ).toBeVisible();
    await expect(page.getByRole("tooltip")).toHaveCount(0);
  });
});
