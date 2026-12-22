import { test, expect } from "@playwright/test";
import fs from "node:fs";
import { spawn } from "node:child_process";
import { once } from "node:events";
test("Read archive over MTProto", async ({ page }) => {
  test.skip(
    !process.env.FIXTURE ||
      !process.env.BASE_URL ||
      !process.env.TEST_PASSWORD_FILE,
  );
  test.setTimeout(60000);
  await page.goto(process.env.BASE_URL);
  await page
    .getByLabel("Archive password", { exact: true })
    .fill(fs.readFileSync(process.env.TEST_PASSWORD_FILE, "utf8").trim());
  await page.getByRole("button", { name: "Unlock archive" }).click();
  await page.getByTitle("Settings", { exact: true }).click();
  const inspect = async () => {
    await page.getByText("Design Team", { exact: true }).first().click();
    await expect(page.locator("#wire-1000")).toContainText(
      "Message number 1000",
    );
    const video = page.locator("#wire-1000 video");
    await expect(video).toBeAttached();
    const partial = await page.request.get(await video.evaluate((v) => v.src), {
      headers: { Range: "bytes=10-109" },
    });
    expect(partial.status()).toBe(206);
    expect((await partial.body()).length).toBe(100);
    await page.locator("#wire-1000 .visual").click();
    await expect
      .poll(() =>
        page.locator(".overlay video").evaluate((el) => el.currentTime),
      )
      .toBeGreaterThan(0);
    await page.keyboard.press("Escape");
    await page.getByText("Load earlier messages").click();
    await expect(page.locator("#wire-901")).toContainText("Message number 901");
    await page.getByTitle("Disconnect reader").click();
  };
  if (process.env.READER_BIN && process.env.MT_ADDRESS) {
    const invite = await page.request.post(
      process.env.BASE_URL + "/api/mtproto/ticket",
      { headers: { "X-Archive": "1" }, data: { account: "main" } },
    );
    expect(invite.ok()).toBe(true);
    const reader = spawn(
      process.env.READER_BIN,
      ["--reader", process.env.MT_ADDRESS],
      { cwd: "..", env: { ...process.env, READER_PORT: "18982" } },
    );
    try {
      reader.stdin.end(await invite.body());
      const url = await Promise.race([
        once(reader.stdout, "data").then(([data]) =>
          data.toString().trim().split(" ").at(-1),
        ),
        once(reader, "exit").then(() => null),
      ]);
      if (!url) throw Error("External reader failed to connect");
      await page.goto(url);
      await inspect();
    } finally {
      reader.kill();
    }
    await page.goto(process.env.BASE_URL);
    await page.getByTitle("Settings", { exact: true }).click();
  }
  const response = await page.request.post(
    process.env.BASE_URL + "/api/mtproto/open",
    { headers: { "X-Archive": "1" }, data: { account: "main" } },
  );
  const { reader } = await response.json();
  await page.goto(process.env.BASE_URL + "/#reader=" + reader + "&local");
  await page.reload();
  await expect(page.getByText("MTProto reader", { exact: true })).toBeVisible({
    timeout: 15000,
  });
  await inspect();
  await expect(page.getByTitle("Settings", { exact: true })).toBeVisible();
});
