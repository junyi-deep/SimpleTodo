import { test, expect } from "@playwright/test";
import { call, root } from "./helpers";
test("同级多选拖动按原顺序确认，取消时不修改任务", async ({
  page,
  request,
}) => {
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
    expandDepth: "3",
    dayFilterTags: "[]",
    autoPostpone: "false",
  });
  const a = await root(request, "同级甲"),
    b = await root(request, "同级乙"),
    dest = await root(request, "新目标");
  await page.setViewportSize({ width: 420, height: 740 });
  await page.goto("/?preview=1");
  await page.getByRole("button", { name: "选择", exact: true }).click();
  await page.getByLabel("选择 同级乙", { exact: true }).check();
  await page.getByLabel("选择 同级甲", { exact: true }).check();
  const drag = async () => {
    const h = (await page
      .locator('[data-node="' + a.id + '"] .drag-handle')
      .boundingBox())!;
    const target = (await page
      .locator('[data-node="' + dest.id + '"]')
      .boundingBox())!;
    await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2);
    await page.mouse.down();
    await page.mouse.move(target.x + 100, target.y + target.height / 2, {
      steps: 10,
    });
    await expect(page.locator(".pointer-drag-preview")).toContainText(
      "2 项 → 新目标",
    );
    await page.mouse.up();
    await expect(page.locator("#confirmation-message")).toContainText(
      "同级甲、同级乙",
    );
  };
  await drag();
  await page.getByRole("button", { name: "取消", exact: true }).click();
  await expect(page.locator("[data-node][data-parent]")).toHaveCount(0);
  await drag();
  await page.getByRole("button", { name: "确认", exact: true }).click();
  const moved = page.locator('[data-parent="' + dest.id + '"]');
  await expect(moved).toHaveCount(2);
  await expect(moved.first()).toHaveAttribute("data-node", a.id);
  await expect(moved.last()).toHaveAttribute("data-node", b.id);
  await expect(page.locator(".task-select:checked")).toHaveCount(0);
});

test("多选任务可在目标行按回车移入该父项", async ({ page, request }) => {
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
    expandDepth: "3",
    dayFilterTags: "[]",
    autoPostpone: "false",
  });
  await root(request, "排期前检查");
  await root(request, "排期后跟进");
  const dest = await root(request, "排期事项");
  await page.goto("/?preview=1");
  await page.getByRole("button", { name: "选择", exact: true }).click();
  await page.getByLabel("选择 排期前检查", { exact: true }).check();
  await page.getByLabel("选择 排期后跟进", { exact: true }).check();
  await page
    .locator('[data-node="' + dest.id + '"] .drag-handle')
    .press("Enter");
  await expect(page.locator("#confirmation-message")).toContainText("排期事项");
  await page.getByRole("button", { name: "确认", exact: true }).click();
  await expect(page.locator('[data-parent="' + dest.id + '"]')).toHaveCount(2);
});
