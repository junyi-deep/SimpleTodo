import { test, expect } from "@playwright/test";
import { call, select } from "./helpers";
test("设置同义词直达、字号间距和动效预览", async ({ request, page }) => {
  await call(request, "Settings", {
    density: "compact",
    typeSize: "normal",
    theme: "light",
  });
  await page.setViewportSize({ width: 620, height: 610 });
  await page.goto("/?preview=1&window=settings");
  const search = page.getByRole("combobox", { name: "搜索设置" });
  await search.fill("置顶");
  await search.press("Enter");
  await expect(page.getByRole("combobox", { name: "显示层级" })).toBeFocused();
  await expect(page.locator('[data-setting="level"]')).toHaveClass(
    /preference-highlight/,
  );
  await expect(page.getByRole("button", { name: "收拢到此屏" })).toBeVisible();
  await select(page, "正文字号", "大号");
  await select(page, "清单间距", "宽松");
  const sample = page.getByLabel("预览清单字号和输入效果");
  await expect(sample).toHaveCSS("font-size", "16px");
  await expect(page.locator(".preference-preview .sample")).toHaveCSS(
    "padding-top",
    "13px",
  );
  await page.getByLabel("预览完成动效").click();
  await expect(sample).toHaveCSS("text-decoration-line", "line-through");
  await page.screenshot({ path: "../.impeccable/review/time-preferences.png" });
  await search.fill("开机");
  await page.getByRole("option", { name: "登录时启动" }).click();
  await expect(page.locator('[data-setting="startup"] input')).toBeFocused();
  await search.fill("免打扰");
  await search.press("Enter");
  await page.getByLabel("安静时段结束后汇总提醒").setChecked(true);
  await expect(page.getByLabel("安静时段开始")).toBeVisible();
  await page.getByLabel("隐藏通知内容").setChecked(true);
  await expect
    .poll(async () => (await call(request, "ReminderSettings")).private)
    .toBe(true);
  await call(request, "Settings", { density: "compact", typeSize: "normal" });
});
test("全局快捷键录制、冲突、取消和恢复默认", async ({ page, request }) => {
  await call(request, "Settings", {
    shortcutQuick: "",
    shortcutSelection: "",
    shortcutMain: "",
    theme: "light",
  });
  await page.setViewportSize({ width: 620, height: 610 });
  await page.goto("/?preview=1&window=settings");
  await page.getByRole("button", { name: "快捷键", exact: true }).click();
  const record = page.getByLabel("录制快速新增任务");
  await record.click();
  await record.press("Control+Shift+J");
  await page.getByLabel("保存快速新增任务").click();
  await expect(page.getByText("快速新增任务已保存")).toBeVisible();
  const selection = page.getByLabel("录制摘录选中文字");
  await selection.click();
  await selection.press("Control+Shift+J");
  await expect(page.getByText(/与「快速新增任务」冲突/)).toBeVisible();
  await selection.press("Escape");
  await expect(selection).toHaveText("点击录制");
  await page.screenshot({ path: "../.impeccable/review/time-hotkeys.png" });
  await page.getByLabel("快速新增任务恢复默认（未绑定）").click();
  await expect(page.getByText("快速新增任务已清空")).toBeVisible();
  expect((await call(request, "Boot")).settings.shortcutQuick).toBe("");
});
