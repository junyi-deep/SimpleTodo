import { test, expect } from "@playwright/test";
import { call, root, select } from "./helpers";
const shift = (date: string, n: number) =>
  new Date(Date.parse(date) + n * 86400000).toISOString().slice(0, 10);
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
    theme: "light",
    animation: "false",
    calendarShowChildren: "true",
    calendarShowCompleted: "false",
    autoPostpone: "false",
    weekMode: "monday",
    rollWorkdays: "false",
  });
  await page.setViewportSize({ width: 1080, height: 720 });
});
test("日历独立选日不填满中间日期，按工作周筛选", async ({ page, request }) => {
  const { today } = await call(request, "Boot");
  await page.goto("/?preview=1&window=calendar");
  const first = today,
    last = shift(today, 2);
  for (const d of [first, last])
    await page
      .getByRole("button", { name: d, exact: true })
      .click({ modifiers: ["ControlOrMeta"] });
  await page.locator('[data-day="' + first + '"]').click({ button: "right" });
  await page
    .getByRole("menuitem", { name: "创建范围任务", exact: true })
    .click();
  await expect(page.getByRole("button", { name: "仅所选日" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await page.getByLabel("任务标题", { exact: true }).fill("精确覆盖");
  await page.getByRole("button", { name: "创建任务", exact: true }).click();
  await expect(
    page.getByLabel("编辑任务：精确覆盖", { exact: true }),
  ).toHaveCount(2);
  const middle = await call(request, "Query", {
    view: "day",
    date: shift(today, 1),
  });
  expect(middle.tasks).toHaveLength(0);
  await page.getByLabel("关闭日期任务", { exact: true }).click();
  await page.getByLabel("日历显示与来源").click();
  await select(page, "一周显示", "仅工作日（周一至周五）");
  await expect(page.locator(".calendar-day")).toHaveCount(30);
  await call(request, "Settings", { weekMode: "monday" });
});
test("日历搜索、任务时段与抽屉切换保持上下文", async ({ page, request }) => {
  const task = await root(request, "安排时间");
  await root(request, "无关任务");
  await page.goto("/?preview=1&window=calendar");
  await page.getByLabel("搜索日历与筛选标签").click();
  await page.getByLabel("搜索日历任务").fill("安排时间");
  await expect(page.locator(".calendar-day .calendar-task")).toHaveCount(1);
  await page.locator(".cal-results button").first().click();
  const drawer = page.getByLabel("日期任务抽屉", { exact: true });
  await drawer.getByLabel("安排执行时段与查看空闲").click();
  await drawer.getByLabel("执行开始").fill("10:30");
  await drawer.getByLabel("执行结束").fill("11:30");
  await drawer.getByRole("button", { name: "保存执行时段" }).click();
  await expect
    .poll(
      async () =>
        (
          await call(request, "CalendarExtras", task.date, task.date)
        ).blocks.filter((b: any) => b.id === task.logicalId).length,
    )
    .toBe(1);
  await drawer.getByLabel("抽屉后一天").click();
  await expect(drawer.getByText("0 项任务", { exact: true })).toBeVisible();
  await drawer.getByLabel("关闭日期任务").click();
  await select(page, "日历范围", "小时周历");
  await expect(
    page.locator(".interval").filter({ hasText: task.title }),
  ).toBeVisible();
  await expect(page.locator(".interval").first()).toContainText("10:30");
});
test("甘特图缩放、折叠、单点里程碑与编辑", async ({ page, request }) => {
  const t = await root(request, "产品交付");
  await call(request, "Create", {
    commandId: crypto.randomUUID(),
    rootId: t.id,
    parentId: t.id,
    title: "检查文档",
    expectedVersion: t.version,
  });
  await page.goto("/?preview=1&window=calendar");
  await select(page, "日历范围", "甘特图");
  await page
    .getByRole("button", { name: "折叠 产品交付", exact: true })
    .click();
  await expect(page.locator(".gantt-row")).toHaveCount(1);
  await page
    .getByRole("button", { name: "展开 产品交付", exact: true })
    .click();
  await page
    .getByLabel("甘特图缩放")
    .getByRole("button", { name: "周", exact: true })
    .click();
  await expect(page.locator(".gantt-day").first()).toBeVisible();
  await page.locator(".gantt-label").filter({ hasText: t.title }).hover();
  await page
    .getByRole("button", { name: "修改里程碑 产品交付", exact: true })
    .click();
  await page.getByLabel("里程碑日期").fill(shift(t.date, 3));
  await page.getByRole("button", { name: "确认调整" }).click();
  await expect(page.locator(".marker")).toHaveCount(1);
  expect((await call(request, "FindTask", t.id)).endAt).toBe(t.endAt);
  await page
    .getByRole("button", { name: "编辑 产品交付", exact: true })
    .count();
  await page.locator(".g-name").first().click();
  await expect(page.getByLabel("任务标题", { exact: true })).toHaveValue(
    t.title,
  );
});
test("待整理任务通过键盘排期，同一任务保留", async ({ page, request }) => {
  const [task] = await call(request, "Create", {
    commandId: crypto.randomUUID(),
    title: "待定会议",
    unscheduled: true,
  });
  const { today } = await call(request, "Boot");
  await page.goto("/?preview=1&window=calendar");
  await page.getByLabel("从收集箱排期").click();
  await page.getByLabel("收集箱排期日期").fill(today);
  await page.getByLabel("排期 待定会议", { exact: true }).press("Enter");
  await expect(
    page.getByLabel("编辑任务：待定会议", { exact: true }),
  ).toBeVisible();
  expect((await call(request, "FindTask", task.id)).date).toBe(today);
});
test("每日规划允许挑选当日重点并跳过当前日期，次日范围不变", async ({
  page,
  request,
}) => {
  const t = await root(request, "周报初稿");
  const end = new Date(shift(t.date, 2) + "T23:59:59").getTime();
  await call(
    request,
    "SetTaskSpan",
    {
      commandId: crypto.randomUUID(),
      id: t.id,
      rootId: t.id,
      expectedVersion: t.version,
    },
    t.startAt,
    end,
  );
  await page.setViewportSize({ width: 402, height: 682 });
  await page.goto("/?preview=1");
  await page.getByRole("button", { name: "打开每日规划与日终整理" }).click();
  const d = page.getByRole("dialog", { name: "每日规划" });
  await d.getByRole("button", { name: "周报初稿" }).click();
  await expect(d.getByRole("button", { name: "周报初稿" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await d.getByRole("button", { name: "日终整理", exact: true }).click();
  await d.getByRole("button", { name: "跳过当天" }).click();
  await expect(d.locator(".entry")).toHaveCount(0);
  expect(
    (await call(request, "Query", { view: "day", date: t.date })).tasks,
  ).toHaveLength(0);
  const next = await call(request, "Query", {
    view: "day",
    date: shift(t.date, 1),
  });
  expect(next.tasks).toHaveLength(1);
  expect(next.tasks[0].endAt).toBe(end);
});

test("甘特指针预览可取消，提交后对照原计划，周吸附始终沿箭头方向移动", async ({
  page,
  request,
}) => {
  const task = await root(request, "季度验收");
  await page.goto("/?preview=1&window=calendar");
  await select(page, "日历范围", "甘特图");
  const end = page.getByLabel("调整结束时间 " + task.title, { exact: true });
  await expect(end).toBeVisible();
  const px = (await page.locator(".gantt-day").first().boundingBox())!.width;
  const drag = async () => {
    const b = (await end.boundingBox())!;
    const x = b.x + b.width / 2,
      y = b.y + b.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + px * 4, y, { steps: 8 });
    await expect(page.locator(".g-preview")).toContainText("+4 天");
  };
  await drag();
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(page.locator(".g-preview")).toHaveCount(0);
  expect((await call(request, "FindTask", task.id)).endAt).toBe(task.endAt);
  await drag();
  await page.mouse.up();
  await expect(page.locator(".late")).toContainText("+4 天");
  await page.getByLabel("按周一吸附").click();
  await end.press("ArrowRight");
  const d = new Date(shift(task.date, 4)).getUTCDay();
  const increment = 7 - ((d + 6) % 7);
  await expect(page.locator(".g-preview")).toContainText(
    "+" + increment + " 天",
  );
  await expect(page.locator(".late")).toContainText(
    "+" + (4 + increment) + " 天",
  );
  await page
    .getByLabel("甘特图缩放")
    .getByRole("button", { name: "月", exact: true })
    .click();
  await expect(page.locator(".late > span")).toHaveCSS("display", "none");
});
test("甘特里程碑点击直接编辑，拖动时允许选择是否调整截止日", async ({
  page,
  request,
}) => {
  const task = await root(request, "提交验收");
  await call(request, "CalendarEdit", {
    id: task.id,
    rootId: task.id,
    expectedVersion: task.version,
    commandId: crypto.randomUUID(),
    calendar: { kind: "milestone", milestone: shift(task.date, 2) },
  });
  await page.goto("/?preview=1&window=calendar");
  await select(page, "日历范围", "甘特图");
  const point = page.locator(".marker");
  await point.click();
  await expect(page.getByLabel("里程碑日期")).toHaveValue(shift(task.date, 2));
  await page.getByLabel("关闭调整计划").click();
  const px = (await page.locator(".gantt-day").first().boundingBox())!.width;
  const b = (await point.boundingBox())!;
  await page.mouse.move(b.x + 8, b.y + 8);
  await page.mouse.down();
  await page.mouse.move(b.x + 8 + px * 3, b.y + 8, { steps: 6 });
  await page.mouse.up();
  await expect(page.getByLabel("里程碑日期")).toHaveValue(shift(task.date, 5));
  await page.getByLabel("同时调整计划截止日").check();
  await page.getByRole("button", { name: "确认调整" }).click();
  await expect(point).toHaveAttribute(
    "aria-label",
    new RegExp(shift(task.date, 5)),
  );
  const changed = await call(request, "FindTask", task.id);
  expect(changed.endAt).toBeGreaterThan(task.endAt);
});

test("缩短甘特范围时先预览受影响子项，再逐项确认", async ({
  page,
  request,
}) => {
  const task = await root(request, "审核交付");
  const end = new Date(shift(task.date, 4) + "T23:59:59").getTime();
  const [updated] = await call(
    request,
    "SetTaskSpan",
    {
      id: task.id,
      rootId: task.id,
      expectedVersion: task.version,
      commandId: crypto.randomUUID(),
    },
    task.startAt,
    end,
  );
  const nodes = await call(request, "Create", {
    commandId: crypto.randomUUID(),
    rootId: task.id,
    parentId: task.id,
    expectedVersion: updated.version,
    title: "独立审校",
    span: { start: end - 60 * 60 * 1000, end },
  });
  await page.goto("/?preview=1&window=calendar");
  await select(page, "日历范围", "甘特图");
  const handle = page.getByLabel("调整结束时间 " + task.title, { exact: true });
  await handle.press("ArrowLeft");
  const dialog = page.getByRole("dialog", { name: "调整计划" });
  await expect(dialog.locator(".repair")).toContainText("独立审校");
  const save = dialog.getByRole("button", { name: "确认调整" });
  await expect(save).toBeDisabled();
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  expect((await call(request, "FindTask", task.id)).endAt).toBe(end);
  await handle.press("ArrowLeft");
  await dialog.locator(".repair input").check();
  await save.click();
  await expect(dialog).toHaveCount(0);
  const child = await call(
    request,
    "FindTask",
    nodes.find((n: any) => n.parentId === task.id).id,
  );
  expect(child.endAt).toBeLessThan(end);
});
test("会议仅对明确时段告警，点击相邻空档可解除重叠", async ({
  page,
  request,
}) => {
  const task = await root(request, "安排校对");
  const start = new Date(task.date + "T09:00:00").getTime();
  const state = {
    sources: ["工作"],
    lastSync: Date.now(),
    events: [
      {
        id: "event",
        calendarId: "工作",
        title: "编辑例会",
        location: "",
        start,
        end: start + 3600000,
        allDay: false,
      },
    ],
  };
  await page.route("**/api/SyncLocalCalendar", (route) =>
    route.fulfill({ json: state }),
  );
  await page.route("**/api/CalendarAvailability", (route) =>
    route.fulfill({
      json: {
        date: task.date,
        minutes: 120,
        slots: [{ start: 600, end: 720 }],
        stale: false,
      },
    }),
  );
  await page.goto("/?preview=1&window=calendar");
  await page.getByRole("button", { name: task.date, exact: true }).click();
  const drawer = page.getByLabel("日期任务抽屉", { exact: true });
  await expect(drawer.locator(".slots .error")).toHaveCount(0);
  await drawer.getByLabel("安排执行时段与查看空闲").click();
  await expect(drawer.locator(".slots .error")).toContainText("编辑例会");
  await drawer
    .getByRole("button", { name: "10:00–12:00", exact: true })
    .click();
  await expect(drawer.getByLabel("执行开始")).toHaveValue("10:00");
  await expect(drawer.locator(".slots .error")).toHaveCount(0);
});
