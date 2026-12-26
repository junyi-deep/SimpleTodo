import { test, expect } from "@playwright/test";
import { call, root, row, tools } from "./helpers";

test.beforeEach(async ({ request }) => {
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
    expandDepth: "5",
    dayFilterTags: "[]",
    inboxFilterTags: "[]",
    dayShowCompleted: "true",
    inboxShowCompleted: "false",
    autoPostpone: "false",
  });
});
test("描述拆成多级步骤，截图可预览、重命名并随任务保存", async ({
  request,
  page,
}) => {
  const t = await root(request, "发布前核验");
  await page.goto("/?preview=1");
  const r = row(page, t.title);
  await r.hover();
  await r.getByLabel("任务设置").click();
  const dlg = page.getByRole("dialog", { name: "任务详情" });
  const desc = dlg.getByLabel("描述", { exact: true });
  await desc.fill("1. 计划\n  - 设计\n  - 不需要\n2. 发版");
  await dlg.getByText("从描述拆分子任务").click();
  await dlg.getByLabel("不需要", { exact: true }).uncheck();
  const picture = await page.screenshot();
  await dlg
    .getByLabel("选择附件")
    .setInputFiles({
      name: "原图.png",
      mimeType: "image/png",
      buffer: picture,
    });
  await dlg.getByLabel("预览 原图.png").click();
  await expect(
    page.getByRole("dialog", { name: "预览图片" }).locator("img"),
  ).toBeVisible();
  await page.getByLabel("关闭预览").click();
  await dlg.getByLabel("重命名附件 原图.png").fill("界面.png");
  await dlg.getByLabel("展开或收起耗时、来源和跟进").click();
  await dlg.getByLabel("预计分钟").fill("35");
  await dlg.getByText("保存修改").click();
  await expect(dlg).toHaveCount(0);
  await expect(row(page, "设计")).toBeVisible();
  await expect(row(page, "不需要")).toHaveCount(0);
  await expect(page.getByLabel("任务完成统计")).toContainText("预计 35 分");
  await page.reload();
  await r.hover();
  await r.getByLabel("任务设置").click();
  await expect(dlg.getByLabel("重命名附件 界面.png")).toBeVisible();
  await expect(desc).toHaveValue("1. 计划\n  - 设计\n  - 不需要\n2. 发版");
  await dlg.getByLabel("预览 界面.png").click();
  await expect(
    page.getByRole("dialog", { name: "预览图片" }).locator("img"),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dlg).toBeVisible();
});
test("搜索跨日期子任务，跳转后返回搜索，进度打开全部步骤", async ({
  request,
  page,
}) => {
  const t = await root(request, "测试项目");
  await call(request, "Create", {
    rootId: t.id,
    parentId: t.id,
    title: "任务确认",
    commandId: crypto.randomUUID(),
    expectedVersion: t.version,
  });
  await page.goto("/?preview=1");
  await row(page, t.title).focus();
  await page.keyboard.press("Control+Shift+p");
  const input = page.getByLabel("全局搜索关键词");
  await input.fill("rwqr");
  const match = page.locator(".finder-result").filter({ hasText: "任务确认" });
  await expect(match).toContainText("测试项目");
  await match.click();
  await expect(row(page, "任务确认")).toBeVisible();
  await page.getByText("返回搜索结果").click();
  await expect(input).toHaveValue("rwqr");
  await expect(match).toBeVisible();
  await page.keyboard.press("Escape");
  await row(page, t.title).locator(".task-progress").click();
  await expect(page.locator(".task-finder")).toContainText("跟随父任务");
  await page.locator(".task-finder").getByText("任务确认").click();
  await page.getByText("返回原任务").click();
  await expect(row(page, t.title)).toBeFocused();
});
test("最近删除、分支影响和整次撤销", async ({ request, page }) => {
  const t = await root(request, "分支");
  await call(request, "Create", {
    rootId: t.id,
    parentId: t.id,
    title: "后代",
    commandId: crypto.randomUUID(),
    expectedVersion: t.version,
  });
  await page.goto("/?preview=1");
  const r = row(page, t.title);
  async function remove() {
    await r.hover();
    await r.getByLabel("删除任务", { exact: true }).click();
    await expect(r.locator(".delete-impact")).toContainText("1 个子任务");
    await r.getByLabel("确认删除任务").click();
    await expect(r).toHaveCount(0);
  }
  await remove();
  await page.keyboard.press("Control+z");
  await expect(r).toBeVisible();
  await remove();
  await page.reload();
  await tools(page, "最近删除");
  await page.getByLabel("最近删除关键词").fill("分支");
  await page.getByLabel("恢复 分支").click();
  await expect(page.locator(".trash-item")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(row(page, "后代")).toBeVisible();
});
test("收集箱逐条处理，命令面板支持上下文改期", async ({ request, page }) => {
  const title = "需要跟进";
  await call(request, "Create", {
    title,
    unscheduled: true,
    commandId: crypto.randomUUID(),
  });
  await page.goto("/?preview=1");
  await tools(page, "整理收集箱");
  await expect(page.locator(".idea")).toHaveText(title);
  await page.keyboard.press("t");
  await expect(page.locator(".idea")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await row(page, title).click();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+k");
  const field = page.getByLabel("命令面板关键词");
  await field.fill("改到明天");
  await field.press("Enter");
  await expect(row(page, title)).toHaveCount(0);
  const data = await call(request, "Query", { view: "all" });
  expect(data.tasks[0].date > data.today).toBeTruthy();
});
test("多行导入先修正缩进，可排除指定行再核对", async ({ page }) => {
  await page.goto("/?preview=1");
  await tools(page, "导入待办");
  await page.locator(".import-content").fill("1. 准备\n\n2. 跳过\n3. 资料");
  await page.getByRole("button", { name: "整理清单" }).click();
  await page.getByLabel("跳过", { exact: true }).uncheck();
  await page.getByLabel("第 3 行向下缩一级").click();
  await page.getByText("预览导入").click();
  await expect(page.locator(".preview-summary")).toContainText("1 个根任务");
  await page.getByText("确认执行").click();
  await expect(row(page, "资料")).toHaveAttribute("data-parent", /.+/);
});
test("等待筛选、临时显示、工作量及固定分母", async ({ request, page }) => {
  const t = await root(request, "等待反馈");
  await call(request, "Update", {
    id: t.id,
    rootId: t.id,
    title: t.title,
    date: t.date,
    postpone: "off",
    color: "none",
    expectedVersion: t.version,
    commandId: crypto.randomUUID(),
    details: { waitingFor: "法务", estimate: 30 },
  });
  await page.goto("/?preview=1");
  await expect(page.locator(".list-explanation")).toContainText("等待 1");
  await page.getByText("临时显示全部").click();
  await expect(row(page, t.title)).toContainText("法务");
  await page.getByText("恢复筛选").click();
  await expect(row(page, t.title)).toHaveCount(0);
  await expect(page.getByLabel("任务完成统计")).toContainText("0 / 1");
});

test("原地粘贴清单时先预览，保留标题和描述", async ({ page, request }) => {
  await root(request, "拆分任务");
  await page.goto("/?preview=1");
  await row(page, "拆分任务").locator(".task-title").click();
  await page.getByLabel("编辑任务标题").evaluate((el) => {
    const data = new DataTransfer();
    data.setData("text/plain", "1. 画原型\n2. 实现页面");
    el.dispatchEvent(
      new ClipboardEvent("paste", {
        bubbles: true,
        cancelable: true,
        clipboardData: data,
      }),
    );
  });
  const dlg = page.getByRole("dialog", { name: "任务详情" });
  await expect(dlg.getByLabel("画原型", { exact: true })).toBeChecked();
  await dlg.getByLabel("展开描述").click();
  await dlg.getByLabel("描述", { exact: true }).fill("保留原始需求");
  await dlg.getByText("保存修改").click();
  await expect(row(page, "画原型")).toBeVisible();
  await expect(row(page, "实现页面")).toBeVisible();
  await expect(row(page, "拆分任务")).toBeVisible();
});

test("刷新后快捷键不撤销其他窗口的完成操作", async ({ page, request }) => {
  await root(request, "窗口甲");
  const b = await root(request, "窗口乙");
  await page.goto("/?preview=1");
  await row(page, "窗口甲").locator(".task-check").click();
  await expect(row(page, "窗口甲")).toHaveClass(/done/);
  await call(request, "Complete", {
    id: b.id,
    rootId: b.id,
    commandId: crypto.randomUUID(),
    expectedVersion: b.version,
    completed: true,
  });
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(row(page, "窗口乙")).toHaveClass(/done/);
  await page.keyboard.press("Control+z");
  await expect(page.getByText(/后续已有修改/).first()).toBeVisible();
  await expect(row(page, "窗口乙")).toHaveClass(/done/);
});
test("未排期任务跟进到期后从日计划直接打开", async ({ request, page }) => {
  const t = await root(request, "未排期跟进", null);
  const b = await call(request, "Boot");
  await call(request, "Update", {
    id: t.id,
    rootId: t.id,
    title: t.title,
    date: null,
    postpone: "off",
    color: "none",
    expectedVersion: t.version,
    commandId: crypto.randomUUID(),
    details: { waitingFor: "法务", followUp: b.today },
  });
  await page.setViewportSize({ width: 375, height: 680 });
  await page.goto("/?preview=1");
  const due = page.getByLabel("查看到期的跟进任务");
  await expect(due).toHaveText(/跟进 1/);
  await due.click();
  await page
    .getByRole("dialog", { name: "到期跟进" })
    .getByText(t.title)
    .click();
  await expect(row(page, t.title)).toBeVisible();
  await row(page, t.title).locator(".task-check").click();
  await expect(due).toHaveCount(0);
});

test("跨窗口编辑保留各自改过的字段，附件重命名冲突允许逐项选择", async ({
  page,
  request,
}) => {
  const t = await root(request, "起始任务");
  const update = {
    id: t.id,
    rootId: t.id,
    title: t.title,
    date: t.date,
    postpone: "off",
    color: "none",
  };
  await call(request, "Update", {
    ...update,
    commandId: crypto.randomUUID(),
    expectedVersion: t.version,
    details: {
      add: [
        {
          name: "原文.txt",
          content: Buffer.from("示例附件").toString("base64"),
        },
      ],
    },
  });
  await page.goto("/?preview=1");
  const r = row(page, t.title);
  await r.hover();
  await r.getByLabel("任务设置").click();
  const d = page.getByRole("dialog", { name: "任务详情" });
  await d.getByLabel("重命名附件 原文.txt").fill("窗口甲.txt");
  await d.getByLabel("描述", { exact: true }).fill("我的新描述");
  const latest = (await call(request, "ReadTree", t.id))[0];
  const file = (await call(request, "TaskFiles", latest.logicalId))[0];
  await call(request, "Update", {
    ...update,
    commandId: crypto.randomUUID(),
    expectedVersion: latest.version,
    title: "改名后的任务",
    details: {
      version: latest.details.version,
      rename: [{ id: file.id, name: "窗口乙.txt" }],
    },
  });
  await d.getByText("保存修改").click();
  await d.getByText("查看最新版本").click();
  const items = d.locator(".conflict-fields label");
  await expect(
    items.filter({ hasText: "标题" }).locator("input"),
  ).toBeChecked();
  await expect(
    items.filter({ hasText: "附件" }).locator("input"),
  ).not.toBeChecked();
  await d.getByText("基于最新版本重试").click();
  await page
    .getByRole("dialog", { name: "请确认" })
    .getByText("确认", { exact: true })
    .click();
  await expect(d).toHaveCount(0);
  const after = (await call(request, "ReadTree", t.id))[0];
  expect(after.title).toBe("改名后的任务");
  expect(after.description).toBe("我的新描述");
  expect((await call(request, "TaskFiles", latest.logicalId))[0].name).toBe(
    "窗口甲.txt",
  );
});
