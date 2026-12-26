import { test, expect } from "@playwright/test";
import { call, root, select, unique } from "./helpers";

test.beforeEach(async ({ request, page }) => {
  const preview = await call(
    request,
    "PreviewImport",
    JSON.stringify({ formatVersion: 1, tasks: [] }),
    "json",
    null,
    true,
  );
  await call(request, "CommitImport", preview.token);
  await call(request, "Settings", { theme: "light", animation: "false" });
  await page.setViewportSize({ width: 1072, height: 712 });
});
test("季度报告可核对成果、保留筛选、生成笔记并恢复草稿", async ({
  request,
  page,
}) => {
  const name = unique("季度报告");
  const r = await root(request, name);
  await call(request, "Complete", {
    id: r.id,
    rootId: r.id,
    commandId: crypto.randomUUID(),
    expectedVersion: r.version,
    completed: true,
  });
  await page.goto("/?preview=1&window=review");
  await page.getByRole("button", { name: "本季度", exact: true }).click();
  const from = await page.getByLabel("统计开始日期").inputValue();
  await page.getByRole("button", { name: "已完成 1", exact: true }).click();
  await expect(page.locator(".report-task")).toContainText(name);
  await page.getByRole("button", { name: "返回任务统计" }).click();
  await expect(page.getByLabel("统计开始日期")).toHaveValue(from);
  await page.getByRole("button", { name: "生成复盘笔记" }).click();
  const body = page.getByLabel("Markdown 笔记内容", { exact: true });
  await expect(body).toHaveValue(new RegExp(name));
  await expect(page.getByText("草稿已暂存", { exact: true })).toBeVisible();
  await page.reload();
  await page.getByRole("button", { name: "复盘", exact: true }).click();
  await page
    .locator(".rv-drafts")
    .getByRole("button", { name: /本季度复盘/ })
    .click();
  await expect(body).toHaveValue(new RegExp(name));
  await page.getByLabel("笔记标题", { exact: true }).fill(name);
  await page.getByLabel("保存笔记", { exact: true }).click();
  await expect(page.getByLabel("复盘笔记").getByText(/^已保存/)).toBeVisible();
  await page.getByLabel("切换笔记预览").click();
  await expect(page.locator(".rv-reference").first()).toContainText(name);
  await page.locator(".rv-reference").first().click();
  await expect(page.getByRole("dialog", { name: "任务详情" })).toBeVisible();
});
test("笔记多窗口对照、恢复历史、清单转换及回收站", async ({
  request,
  page,
}) => {
  const name = unique("计划明细");
  const note = await call(request, "SaveNote", {
    title: name,
    content: "- 交付报告\n  - 核对数据",
  });
  await page.goto("/?preview=1&window=review&noteId=" + note.id);
  const body = page.getByLabel("Markdown 笔记内容", { exact: true });
  await expect(body).toHaveValue(note.content);
  await call(request, "SaveNote", { ...note, content: "同步修改" });
  await body.fill(note.content + "\n  - 完成归档");
  const save = page.getByLabel("保存笔记", { exact: true });
  await save.click();
  const modal = page.getByRole("dialog", { name: "笔记版本对照" });
  await expect(modal).toContainText("同步修改");
  await modal.getByRole("button", { name: "合并至草稿" }).click();
  await save.click();
  await expect(page.getByLabel("复盘笔记").getByText(/^已保存/)).toBeVisible();
  await page.getByLabel("笔记版本历史").click();
  await page.locator(".rv-history button").first().click();
  await expect(modal).toContainText("同步修改");
  await modal.getByRole("button", { name: "关闭版本对照" }).click();
  await body.selectText();
  await page.getByLabel("选中清单转今日任务").click();
  await page
    .getByRole("dialog", { name: "请确认" })
    .getByRole("button", { name: "确认", exact: true })
    .click();
  await expect(page.locator(".rv-linked button")).toHaveCount(3);
  await expect(page.locator(".report-task")).toHaveCount(1);
  await page.getByLabel("删除笔记", { exact: true }).click();
  await page
    .getByRole("dialog", { name: "请确认" })
    .getByRole("button", { name: "确认", exact: true })
    .click();
  await select(page, "笔记分类", "回收站");
  await page.getByRole("button", { name: "恢复笔记 " + name }).click();
  await select(page, "笔记分类", "全部笔记");
  await page.getByLabel("搜索笔记").fill("核对数据");
  await expect(page.locator(".rv-snippet mark").first()).toHaveText("核对数据");
  await page.locator(".note-item").filter({ hasText: name }).click();
  await expect(body).toHaveValue(/\[\[任务:/);
  expect(
    await body.evaluate((e: HTMLTextAreaElement) =>
      e.value.slice(e.selectionStart, e.selectionEnd),
    ),
  ).toBe("核对数据");
});
test("笔记模板、置顶归档、Markdown 文件导入与单篇导出", async ({ page }) => {
  await page.goto("/?preview=1&window=review");
  await page.getByRole("button", { name: "复盘", exact: true }).click();
  await page.getByLabel("笔记模板", { exact: true }).click();
  await page.getByRole("button", { name: "会议纪要", exact: true }).click();
  await expect(page.getByLabel("笔记标题")).toHaveValue(
    /^\d{4}-\d{2}-\d{2} 会议纪要$/,
  );
  const title = unique("测试纪要");
  await page.getByLabel("笔记标题").fill(title);
  await page.getByLabel("置顶笔记", { exact: true }).click();
  await page.getByLabel("归档笔记", { exact: true }).click();
  await page.getByLabel("保存笔记", { exact: true }).click();
  await expect(page.getByLabel("复盘笔记").getByText(/^已保存/)).toBeVisible();
  const downloading = page.waitForEvent("download");
  await page.getByLabel("导出此篇 Markdown 笔记").click();
  expect((await downloading).suggestedFilename()).toBe(title + ".md");
  await page.getByLabel("返回笔记列表").click();
  await expect(
    page.locator(".note-item").filter({ hasText: title }),
  ).toHaveCount(0);
  await select(page, "笔记分类", "归档");
  await expect(
    page.locator(".note-item").filter({ hasText: title }),
  ).toHaveCount(1);
  const file = unique("外部笔记");
  await page.locator("input[type=file]").setInputFiles({
    name: file + ".md",
    mimeType: "text/markdown",
    buffer: Buffer.from("外部内容"),
  });
  await expect(
    page.locator(".note-item").filter({ hasText: file }),
  ).toHaveCount(1);
});
