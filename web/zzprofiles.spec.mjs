import { test, expect } from "@playwright/test";
import fs from "node:fs";
test("Local changes and account isolation", async ({ page }) => {
  test.skip(
    !process.env.FIXTURE ||
      !process.env.TEST_PASSWORD_FILE ||
      !process.env.BASE_URL,
  );
  await page.goto(process.env.BASE_URL);
  await page
    .getByLabel("Archive password", { exact: true })
    .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
  await page.getByRole("button", { name: "Unlock archive" }).click();
  await page.getByTitle("Settings", { exact: true }).click();
  await page.getByRole("button", { name: "Storage", exact: true }).click();
  await expect(page.getByText(/of original media/)).toBeVisible();
  await page.getByRole("button", { name: "Back", exact: true }).click();
  await page.getByText("Backup history").click();
  await expect(page.getByText(/No backups yet/)).toBeVisible();
  await page.getByRole("button", { name: "People", exact: true }).click();
  await page
    .locator(".directory button")
    .filter({ hasText: "Charlie" })
    .first()
    .click();
  await page.getByLabel("Local name").fill("Renamed friend");
  await page.getByText("Save name").click();
  await expect(page.locator(".directory")).toContainText("Renamed friend");
  await page
    .locator(".sidebar .chat")
    .filter({ hasText: "Design Team" })
    .click();
  await page.locator('[data-message="996"]').click({ button: "right" });
  await page.getByRole("button", { name: "Delete message" }).click();
  await expect(page.locator(".thread > header")).toContainText("999 messages");
  await page.keyboard.press("Escape");
  await expect(page.getByText("Select a chat to start reading")).toBeVisible();
  await page.getByTitle("Switch account").click();
  await page.getByText("Add account").click();
  await page.getByLabel("Local account name").fill("Work");
  await page.getByText("Continue to Telegram").click();
  await expect(page.getByLabel("API ID")).toBeVisible({ timeout: 12000 });
  await page.getByRole("button", { name: "Archive", exact: true }).click();
  await expect(page.getByText("No archived chats")).toBeVisible();
  const id = await page.evaluate(() => sessionStorage.profile);
  expect(id).toMatch(/^[a-f0-9]{24}$/);
  const media = await page.request.get(
    process.env.BASE_URL + "/api/profile/" + id + "/media/d3",
  );
  expect(media.ok()).toBeFalsy();
  await page.getByTitle("Switch account").click();
  await page.getByTitle("Rename account").last().click();
  await page.getByLabel("Local account name").fill("Business");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByTitle("Switch account")).toContainText("Business");
  await page.getByTitle("Switch account").click();
  await page.getByText("Main account").click();
  await expect(page.locator(".sidebar")).toContainText("Design Team");
});

test("Account after restart", async ({ page }) => {
  test.skip(
    !process.env.AFTER_RESTART ||
      !process.env.FIXTURE ||
      !process.env.TEST_PASSWORD_FILE ||
      !process.env.BASE_URL,
  );
  await page.goto(process.env.BASE_URL);
  await page
    .getByLabel("Archive password", { exact: true })
    .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
  await page.getByRole("button", { name: "Unlock archive" }).click();
  await page.getByTitle("Switch account").click();
  await page.getByText("Business").click();
  await expect(page.getByText("No archived chats")).toBeVisible();
});

test("Remove only a local attachment after restart", async ({ page }) => {
  test.skip(
    !process.env.AFTER_RESTART ||
      !process.env.FIXTURE ||
      !process.env.TEST_PASSWORD_FILE ||
      !process.env.BASE_URL,
  );
  await page.goto(process.env.BASE_URL);
  await page
    .getByLabel("Archive password", { exact: true })
    .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
  await page.getByRole("button", { name: "Unlock archive" }).click();
  await page
    .locator(".sidebar .chat")
    .filter({ hasText: "Design Team" })
    .click();
  const msg = page.locator('[data-message="1000"]');
  await msg.getByTitle("Message actions").click();
  await page.getByLabel(/Only Example.mp4/).check();
  await page.getByRole("button", { name: "Remove media" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(msg).toContainText("Message number 1000");
  await expect(msg.locator(".visual")).toHaveCount(0);
  expect(
    (await page.request.get(process.env.BASE_URL + "/api/media/d3")).status(),
  ).toBe(404);
});

for (const width of [1280, 390]) {
  test("Profile and rename in a private chat " + width, async ({ page }) => {
    test.skip(
      !process.env.FIXTURE ||
        !process.env.TEST_PASSWORD_FILE ||
        !process.env.BASE_URL,
    );
    await page.setViewportSize({ width, height: 820 });
    await page.goto(process.env.BASE_URL);
    await page
      .getByLabel("Archive password", { exact: true })
      .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
    await page.getByRole("button", { name: "Unlock archive" }).click();
    const sidebar = page.locator(".sidebar .chat").filter({ hasText: "Zoe" });
    await sidebar.click();
    const header = page.locator(".thread > header .flex");
    await header.click();
    const profile = page.locator(".memberProfile");
    await expect(profile).toContainText("@zoe_example");
    await expect(profile.getByText("777", { exact: true })).toBeVisible();
    await expect(profile.locator(".sharedChats .chat")).toHaveCount(1);
    await expect(profile.locator(".sharedChats")).toContainText(
      "Weekend walks",
    );
    await page.getByRole("button", { name: "Close panel" }).click();
    await expect(profile).toHaveCount(0);
    await header.click();
    await page.getByLabel("Local name").fill("Zoe at work");
    await page.getByRole("button", { name: "Save name" }).click();
    await expect(header).toContainText("Zoe at work");
    await expect(sidebar).toContainText("Zoe at work");
    await page.getByTitle("Chat info").click();
    await expect(page.getByLabel("Local name")).toHaveValue("Zoe at work");
    await page.getByRole("button", { name: "Reset name" }).click();
    await expect(header).toContainText("Zoe Morris");
    await expect(sidebar).toContainText("Zoe Morris");
    await header.click();
    await profile.locator(".sharedChats .chat").click();
    await expect(header).toContainText("Weekend walks");
  });
}
