import { test, expect } from "@playwright/test";
import { call, root, row } from "./helpers";
test.beforeEach(async ({ request, page }) => {
  const reset = await call(
    request,
    "PreviewImport",
    JSON.stringify({ formatVersion: 1, tasks: [] }),
    "json",
    null,
    true,
  );
  await call(request, "CommitImport", reset.token);
  await call(request, "Settings", {
    theme: "light",
    animation: "false",
    notificationPrompted: "true",
    autoPostpone: "false",
  });
  await page.setViewportSize({ width: 375, height: 680 });
});
test("独立子任务可关联专注、排队和修正记录", async ({ request, page }) => {
  const r = await root(request, "准备季度汇报");
  const tasks = await call(request, "Create", {
    commandId: crypto.randomUUID(),
    parentId: r.id,
    rootId: r.id,
    title: "提取指标",
    expectedVersion: r.version,
  });
  const child = tasks.find((x: any) => x.parentId);
  await page.goto("/?preview=1&window=focus");
  await page.getByRole("button", { name: "15 分钟", exact: true }).click();
  await page.getByRole("button", { name: /今日队列/ }).click();
  await page.getByTitle(/加入队列.*提取指标/).click();
  await expect(page.getByRole("combobox", { name: "关联任务" })).toContainText(
    "提取指标",
  );
  await page.screenshot({ path: "../.impeccable/review/time-focus-queue.png" });
  await page.getByRole("button", { name: "开始专注", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "暂停", exact: true }),
  ).toBeVisible();
  const boot = await call(request, "Boot");
  expect(boot.focus.taskId).toBe(child.id);
  expect(boot.focus.duration).toBe(900);
  await call(request, "Focus", "stop", 0, null);
  await page.reload();
  await page.getByRole("button", { name: "记录", exact: true }).click();
  await page.getByRole("button", { name: "补记" }).click();
  await page.getByLabel("净时长（秒）").fill("540");
  await page.getByRole("button", { name: "保存记录" }).click();
  await expect(page.getByText(/9 分钟.*已修正/)).toBeVisible();
});
test("全天生日可静音改名、预览日期和生成准备清单", async ({
  request,
  page,
}) => {
  const now = new Date();
  now.setDate(now.getDate() + 8);
  const date = [
    now.getFullYear(),
    String(now.getMonth() + 1).padStart(2, "0"),
    String(now.getDate()).padStart(2, "0"),
  ].join("-");
  await page.goto("/?preview=1&window=focus");
  await page.getByRole("button", { name: "事项倒计时", exact: true }).click();
  await page.getByRole("button", { name: "新建", exact: true }).click();
  await page.getByLabel("事项名称").fill("纪念日");
  await page.getByLabel("按天显示").check();
  await page.getByLabel("目标日期").fill(date);
  await page.getByRole("combobox", { name: "倒计时周期" }).click();
  await page.getByRole("option", { name: "每年", exact: true }).click();
  await page.getByLabel("在日历显示").check();
  await expect(page.locator(".cycle-preview>div")).toHaveCount(3);
  await page.screenshot({ path: "../.impeccable/review/time-countdown.png" });
  await page.getByLabel("开启提醒").uncheck();
  await page.getByRole("button", { name: "保存事项" }).click();
  await page.locator("summary").filter({ hasText: "已静音" }).click();
  await page
    .getByRole("button", { name: /纪念日/ })
    .first()
    .click();
  await expect(page.getByLabel("开启提醒")).not.toBeChecked();
  await page.getByLabel("事项名称").fill("新纪念日");
  await page.getByRole("button", { name: "保存事项" }).click();
  await expect(page.getByText("已静音", { exact: false })).toBeVisible();
  const item = (await call(request, "Boot")).countdowns[0];
  expect(item.enabled).toBe(false);
  expect(item.onCalendar).toBe(true);
  await page.locator("summary").filter({ hasText: "已静音" }).click();
  await page.getByLabel("生成准备清单").click();
  await page.getByRole("button", { name: "创建 2 个任务" }).click();
  await expect(page.getByText("已生成准备任务")).toBeVisible();
});
test("提醒气泡无横向溢出、单次与七天时间表联动", async ({ request, page }) => {
  const task = await root(request, "核对数据");
  await page.goto("/?preview=1");
  await row(page, task.title).hover();
  await row(page, task.title).getByLabel("设置提醒", { exact: true }).click();
  const panel = page.locator(".reminder-popover");
  await panel.getByRole("button", { name: "仅一次", exact: true }).click();
  await panel.getByLabel("安静时段也提醒").check();
  expect(
    await panel.evaluate((e) => e.scrollWidth <= e.clientWidth),
  ).toBeTruthy();
  await panel.getByRole("button", { name: "保存提醒" }).click();
  await expect(row(page, task.title).locator(".task-reminder")).toBeVisible();
  await page.getByLabel("工具菜单").click();
  await page.getByRole("button", { name: /错过的提醒/ }).click();
  await page.getByRole("button", { name: "未来七天" }).click();
  await expect(
    page.getByRole("dialog", { name: "提醒中心" }).getByText(task.title),
  ).toBeVisible();
  await page.screenshot({ path: "../.impeccable/review/time-notices.png" });
});
test("详情编辑保留提醒模式，允许改成截止前并移除", async ({
  request,
  page,
}) => {
  const task = await root(request, "复核清单");
  await page.goto("/?preview=1");
  const dialog = page.getByRole("dialog", { name: "任务详情" });
  const kind = dialog.getByRole("combobox", { name: "提醒方式" });
  async function open() {
    await row(page, task.title).hover();
    await row(page, task.title).getByLabel("任务设置", { exact: true }).click();
    await expect(kind).toBeVisible();
  }
  async function save() {
    await dialog.getByRole("button", { name: "保存修改", exact: true }).click();
    await expect(dialog).toHaveCount(0);
    return (
      await call(request, "Query", { view: "day", date: task.date })
    ).tasks.find((t: any) => t.id === task.id);
  }
  await open();
  await kind.click();
  await page.getByRole("option", { name: "仅一次", exact: true }).click();
  await dialog.getByLabel("安静时段也提醒").check();
  const first = await save();
  expect(first.alarm.kind).toBe("once");
  await open();
  await expect(kind).toContainText("仅一次");
  await dialog.getByLabel("任务标题").fill("复核数字");
  task.title = "复核数字";
  const second = await save();
  expect(second.alarm).toEqual(first.alarm);
  await open();
  const d = new Date(Date.now() + 60 * 60 * 1000);
  const local = new Date(d.getTime() - d.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16);
  await dialog.getByLabel("结束时间", { exact: true }).fill(local);
  await kind.click();
  await page.getByRole("option", { name: "截止前", exact: true }).click();
  await dialog.getByLabel("提前分钟数").fill("10");
  await expect(dialog.getByText(/下一次/)).toBeVisible();
  await page.screenshot({ path: "../.impeccable/review/time-details.png" });
  const third = await save();
  expect(third.alarm.kind).toBe("end");
  expect(third.alarm.fireAt).toBe(new Date(local).getTime() - 10 * 60000);
  await open();
  await kind.click();
  await page.getByRole("option", { name: "不提醒", exact: true }).click();
  const last = await save();
  expect(last.alarm).toBeFalsy();
});
