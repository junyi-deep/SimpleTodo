import { test, expect } from "@playwright/test";
import { call, select } from "./helpers";
const panels = {
  general: "常规",
  appearance: "外观与窗口",
  keys: "快捷键",
  data: "本地数据",
  tags: "标签",
  about: "关于",
};
for (const width of [400, 480, 760, 1100])
  test(
    "设置分栏适配 " + width + "px，所有图标可用且无横向滚动",
    async ({ request, page }) => {
      await call(request, "Settings", {
        theme: width === 480 || width === 1100 ? "dark" : "light",
        animation: "false",
        typeSize: width === 480 ? "large" : "normal",
      });
      await page.setViewportSize({ width, height: 710 });
      await page.goto("/?preview=1&window=settings");
      const nav = page.getByRole("navigation", { name: "设置分类" });
      await expect(nav.getByRole("button")).toHaveCount(6);
      const icon = nav.getByRole("button", { name: "快捷键" });
      await icon.hover();
      await expect(page.getByRole("tooltip")).toContainText("快捷键");
      await expect(nav.locator("button span").first()).toBeVisible({
        visible: width > 620,
      });
      for (const [key, name] of Object.entries(panels)) {
        const item = nav.getByRole("button", { name, exact: true });
        await item.click();
        await expect(item).toHaveAttribute("aria-current", "page");
        const panel = page.locator('[data-panel="' + key + '"]');
        await expect(panel).toBeVisible();
        if (key === "about") await select(page, "更新代理", "自定义代理");
        if (key === "data")
          await panel.locator(".local-calendar-settings summary").click();
        if (key === "tags")
          await expect(panel.getByLabel("标签名称 1")).toBeVisible();
        await page.evaluate(() => document.fonts.ready);
        const bounds = await item.evaluate((el) => {
          const rect = el.getBoundingClientRect();
          const svg = el.querySelector("svg")!.getBoundingClientRect();
          return (
            svg.width >= 15 && svg.left >= rect.left && svg.right <= rect.right
          );
        });
        expect(bounds).toBe(true);
        expect(
          await panel.evaluate((el) => el.scrollWidth - el.clientWidth),
          name,
        ).toBeLessThanOrEqual(1);
        expect(
          await nav.evaluate((el) => el.scrollWidth - el.clientWidth),
          name,
        ).toBeLessThanOrEqual(1);
        if (width === 400 || width === 1100)
          await page.screenshot({
            path:
              "../.impeccable/review/preferences-" + width + "-" + key + ".png",
            animations: "disabled",
          });
      }
    },
  );
