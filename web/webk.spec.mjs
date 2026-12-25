import fs from "node:fs";
import { test, expect } from "@playwright/test";
if (process.env.WEBK_TEST_PORT)
  test.use({
    launchOptions: {
      args: [
        "--host-resolver-rules=MAP 127.0.0.1:8091 127.0.0.1:" +
          process.env.WEBK_TEST_PORT,
      ],
    },
  });
test("Local Web K renders avatars, stickers and maps and streams archived media", async ({
  page: archive,
}) => {
  test.skip(
    !process.env.WEBK_FIXTURE ||
      !process.env.BASE_URL ||
      !process.env.TEST_PASSWORD_FILE,
  );
  test.setTimeout(45000);
  await archive.goto(process.env.BASE_URL);
  await archive
    .getByLabel("Archive password", { exact: true })
    .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
  await archive.getByRole("button", { name: "Unlock archive" }).click();
  await archive.getByTitle("Settings", { exact: true }).click();
  await expect(archive.getByText("Download client invite")).toHaveCount(0);
  await expect(archive.getByText("Location messages")).toHaveCount(0);
  for (const pattern of [
    "https://tileservers.com/**",
    "https://tile.openstreetmap.org/**",
  ])
    await archive
      .context()
      .route(pattern, (r) => r.fulfill({ path: "../examples/lake.jpg" }));
  const popup = archive.waitForEvent("popup");
  await archive
    .getByRole("button", { name: "Open in Telegram Web (experimental)" })
    .click();
  const page = await popup;
  const files = new Set();
  let older = false;
  page.context().on("response", (res) => {
    const url = new URL(res.url());
    if (url.pathname.startsWith("/local/media/") && res.status() === 206)
      files.add(url.pathname);
    if (
      url.pathname === "/local/tl/page" &&
      Number(url.searchParams.get("before")) > 0 &&
      res.ok()
    )
      older = true;
  });
  await page
    .getByText("Design Team", { exact: true })
    .first()
    .click({ timeout: 15000 });
  await expect(
    page.getByText("Message number 998", { exact: true }).first(),
  ).toBeVisible({ timeout: 10000 });
  await expect(page.locator(".archive-map").first()).toBeAttached();
  await page.locator(".archive-map").first().scrollIntoViewIfNeeded();
  await expect(page.locator(".archive-map img").first()).toBeAttached();
  await expect.poll(() => files.has("/local/media/d5")).toBe(true);
  await expect.poll(() => files.has("/local/media/avatar42")).toBe(true);
  for (const selector of [
    ".archive-map img",
    "img.media-sticker",
    "img.avatar-photo",
  ]) {
    await expect
      .poll(() =>
        page
          .locator(selector)
          .first()
          .evaluate((el) => el.naturalWidth),
      )
      .toBeGreaterThan(0);
  }
  await page.mouse.move(850, 400);
  await page.mouse.wheel(0, -480);
  for (const file of ["d6", "d7"])
    await expect.poll(() => files.has("/local/media/" + file)).toBe(true);
  // Web K defers loading offscreen media. Exercise both signed-in range requests.
  for (const key of ["d3", "d4"]) {
    const status = await page.evaluate(
      async (key) =>
        (
          await fetch("/local/media/" + key, {
            headers: { Range: "bytes=0-99" },
          })
        ).status,
      key,
    );
    expect(status).toBe(206);
  }
  await expect.poll(() => files.size).toBeGreaterThanOrEqual(2);
  await page.mouse.move(850, 400);
  await expect
    .poll(async () => {
      await page.mouse.wheel(0, -3800);
      return older;
    })
    .toBe(true);
  await page
    .getByRole("button", { name: "Local archive · Disconnect" })
    .click({ timeout: 4000 });
  await expect(page.getByText(/available in Archive Settings/)).toBeVisible();
});
