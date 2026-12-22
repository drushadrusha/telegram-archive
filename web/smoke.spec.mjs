import { test, expect } from "@playwright/test";
import fs from "node:fs";
test.setTimeout(120000);
for (const [width, height] of [
  [1280, 850],
  [390, 844],
])
  test("Archive " + width, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(process.env.BASE_URL || "http://localhost:8080");
    const secret = fs
      .readFileSync(
        process.env.TEST_PASSWORD_FILE || "../secrets/password",
        "utf8",
      )
      .trim();
    if (
      (
        await (
          await page.request.get(
            (process.env.BASE_URL || "http://localhost:8080") +
              "/api/auth/setup",
          )
        ).json()
      ).needed
    ) {
      await page.getByLabel("New archive password").fill(secret);
      await page.getByLabel("Confirm password").fill(secret + "1");
      await page.getByRole("button", { name: "Create archive" }).click();
      await expect(page.getByText("The passwords do not match.")).toBeVisible();
      await page.getByLabel("Confirm password").fill(secret);
      await page.getByRole("button", { name: "Create archive" }).click();
      await page.getByLabel("API ID").fill("1234");
      await page.getByLabel("API Hash").fill("short");
      await page.getByRole("button", { name: "Save and connect" }).click();
      await expect(page.getByRole("alert")).toContainText("32 hexadecimal");
      await page.getByRole("button", { name: "Go to archive" }).click();
    } else {
      await page.getByLabel("Archive password", { exact: true }).fill(secret);
      await page.getByRole("button", { name: "Unlock archive" }).click();
    }
    await expect(page.getByText("Local Archive")).toBeVisible();
    await page.getByRole("button", { name: /Message examples/ }).click();
    await expect(page.locator(".demoList img").first()).toBeVisible();
    await page
      .locator(".demoList img")
      .first()
      .evaluate((img) => img.decode());
    await page.screenshot({ path: "/tmp/demo-chat" + width + ".png" });
    await page.getByRole("button", { name: "Media", exact: true }).click();
    await expect(page.locator(".demoList .lottie svg")).toHaveCount(1);
    await page
      .getByRole("button", { name: "Play or pause voice message" })
      .click();
    await expect
      .poll(() => page.locator(".voice audio").evaluate((v) => v.currentTime))
      .toBeGreaterThan(0);
    const note = page.locator(".videoNote");
    const widthBefore = (await note.boundingBox()).width;
    await note.click();
    await expect(note).toHaveClass(/playing/);
    await expect
      .poll(async () => (await note.boundingBox()).width)
      .toBeGreaterThan(widthBefore);
    await expect
      .poll(() =>
        note.locator("circle").last().getAttribute("stroke-dashoffset"),
      )
      .not.toBe("1");
    await expect
      .poll(() => page.locator(".voice audio").evaluate((v) => v.paused))
      .toBe(true);
    await note.evaluate((v) => v.scrollIntoView({ block: "center" }));
    await page.screenshot({ path: "/tmp/arc-note" + width + ".png" });
    await note.click();
    await expect(note).not.toHaveClass(/playing/);
    if (width === 1280 && !process.env.FIXTURE) {
      await page.locator(".circle .speech button").click();
      await expect(page.locator(".circle .transcript")).toHaveText(/\w+/, {
        timeout: 90000,
      });
    }
    await page.getByRole("button", { name: "Simplified", exact: true }).click();
    await expect(page.getByText("Poll", { exact: true })).toBeVisible();
    await page
      .getByRole("button", { name: "Unavailable", exact: true })
      .click();
    await expect(page.getByText("Excluded from backups")).toBeVisible();
    await page.getByRole("button", { name: "Back to archive" }).click();
    if (process.env.FIXTURE) {
      await page.getByRole("button", { name: "People", exact: true }).click();
      await page.locator(".directory .person").first().click();
      await page.locator(".sharedChats .chat").first().click();
      await expect(page.locator(".lastRow")).toHaveCSS(
        "padding-bottom",
        "32px",
      );

      await expect(page.locator(".bubble").last()).toContainText(
        "Message number 1000",
      );
      await page
        .locator(".speakerPhoto img")
        .last()
        .evaluate((img) => img.decode());
      await page.waitForTimeout(600);
      await page.screenshot({ path: "/tmp/chat" + width + ".png" });
      await expect(page.locator(".eventText")).toContainText(
        "joined the group via an invite link",
      );
      await expect(page.locator(".speakerName").last()).toContainText(
        "@charlie_example",
      );
      await page.locator(".speakerPhoto").last().click();
      await expect(page.locator(".memberProfile")).toContainText("Telegram ID");
      await expect(page.locator(".memberProfile")).toContainText(
        "@charlie_example",
      );
      await page.getByRole("button", { name: "Back to members" }).click();
      await expect(page.locator(".roster .person")).toHaveCount(2);
      await expect(page.locator(".roster")).toContainText("Other authors");
      await page.getByPlaceholder("Search name, username or ID").fill("5555");
      await expect(page.locator(".roster .person")).toHaveCount(1);
      await page.locator(".roster .person").click();
      await expect(page.locator(".memberProfile")).toContainText("deleted");
      await page.getByRole("button", { name: "Back to members" }).click();
      await page.getByRole("button", { name: "Close panel" }).click();
      await page.getByTitle("Search chat").click();
      await page.getByPlaceholder("Search messages").fill("number 850");
      await page.locator(".info .chat").first().click();
      await expect(page.locator(".highlight")).toContainText("850");
      if (width < 730) await page.locator(".mobile").click();
    } else await expect(page.getByText("No archived chats")).toBeVisible();
    await page.getByRole("button", { name: "Telegram", exact: true }).click();
    await expect(page.locator("article")).toBeVisible();
    expect(errors).toEqual([]);
  });

test("Local video and protected range requests", async ({ page }) => {
  test.skip(!process.env.VIDEO);
  const base = process.env.BASE_URL;
  const src = base + "/api/media/d3";
  expect((await page.request.get(src)).status()).toBe(401);
  await page.goto(base);
  await page
    .getByLabel("Archive password")
    .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
  await page.getByRole("button", { name: "Unlock archive" }).click();
  await page.getByText("Design Team").first().click();
  const partial = await page.request.get(src, {
    headers: { Range: "bytes=0-99" },
  });
  expect(partial.status()).toBe(206);
  expect((await partial.body()).length).toBe(100);
  await page.locator(".visual").first().click();
  await expect
    .poll(() => page.locator(".overlay video").evaluate((v) => v.currentTime), {
      timeout: 12000,
    })
    .toBeGreaterThan(0);
  await page.keyboard.press("Escape");
  const speech = page.locator(".attachment:has(.voice) .speech");
  await expect(speech).toBeAttached();
  if (
    !process.env.AFTER_RESTART &&
    (await speech.getByText("Transcribe", { exact: true }).count())
  )
    await speech.getByText("Transcribe", { exact: true }).click();
  await expect(speech.locator(".transcript")).toHaveText(/lake/i, {
    timeout: process.env.AFTER_RESTART ? 3000 : 90000,
  });
  const word = "lake";
  await page.getByTitle("Search chat").click();
  await page.getByPlaceholder("Search messages").fill(word);
  await expect(page.locator(".info .chat").first()).toContainText(word);

  await expect(page.locator(".overlay")).toHaveCount(0);
});
