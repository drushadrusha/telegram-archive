import { test, expect } from "@playwright/test";
import fs from "node:fs";

for (const width of [1280, 390])
  test("Local wallpapers " + width, async ({ page }) => {
    test.skip(!process.env.BASE_URL || !process.env.TEST_PASSWORD_FILE);
    const base = process.env.BASE_URL;
    const secret = fs
      .readFileSync(process.env.TEST_PASSWORD_FILE, "utf8")
      .trim();
    await page.setViewportSize({ width, height: 840 });
    await page.goto(base);
    if (
      (await (await page.request.get(base + "/api/auth/setup")).json()).needed
    ) {
      await page.getByLabel("New archive password").fill(secret);
      await page.getByLabel("Confirm password").fill(secret);
      await page.getByRole("button", { name: "Create archive" }).click();
      await page.getByRole("button", { name: "Go to archive" }).click();
    } else {
      await page.getByLabel("Archive password", { exact: true }).fill(secret);
      await page.getByRole("button", { name: "Unlock archive" }).click();
    }
    await page.getByTitle("Settings", { exact: true }).click();
    const paper = page.locator("main > [data-wallpaper]");
    const click = (name) =>
      page.getByRole("button", { name, exact: true }).click();
    await click("Dark");
    await expect(paper).toHaveCSS("background-color", "rgb(15, 15, 16)");
    await click("Light");
    await expect(paper).toHaveCSS("background-image", /gradient/);
    for (const name of [
      "Day",
      "Night",
      "Daisies",
      "Meadow",
      "Sunrise",
      "Classic",
    ]) {
      await click(name);
      await expect(paper).toHaveAttribute("data-wallpaper", name);
      const url = await paper.evaluate(
        (el, pattern) =>
          pattern
            ? getComputedStyle(el, "::before").maskImage
            : getComputedStyle(el).backgroundImage,
        ["Day", "Night"].includes(name),
      );
      expect(url).toContain(base + "/wallpapers/");
      await page.evaluate(async (css) => {
        const image = new Image();
        image.src = css.split('"')[1];
        await image.decode();
      }, url);
    }
    await page.screenshot({ path: "/tmp/arc-wall" + width + ".png" });
    await page.reload();
    await expect(paper).toHaveAttribute("data-wallpaper", "Classic");
    await page.getByTitle("Settings", { exact: true }).click();
    await click("Match theme");
    await expect(paper).toHaveAttribute("data-wallpaper", "Auto");
    await click("Back");
    await page.getByRole("button", { name: /Message examples/ }).click();
    await expect(page.locator(".demoList img").first()).toBeVisible();
    await page.screenshot({ path: "/tmp/arc-wallchat" + width + ".png" });
  });
