import { test, expect } from "@playwright/test";
for (const width of [390, 1280]) {
  test("Keep archive position at " + width, async ({ page }) => {
    test.skip(!process.env.BASE_URL);
    const status = { state: "ready", job: [], wait: 0 };
    let release, releasePage;
    const media = new Promise((r) => (release = r)),
      older = new Promise((r) => (releasePage = r));
    let before = 0;
    await page.setViewportSize({ width, height: 840 });
    await page.route("**/api/**", async (r) => {
      const u = new URL(r.request().url()),
        path = u.pathname.slice(5);
      if (path === "events")
        return r.fulfill({
          contentType: "text/event-stream",
          body: "data: " + JSON.stringify(status) + "\n\n",
        });
      if (path === "media/test") {
        await media;
        return r.fulfill({ path: "../examples/lake.jpg" });
      }
      if (path === "archive/chats/u1/messages") {
        const after = Number(u.searchParams.get("after"));
        const end = Number(u.searchParams.get("before") || 241);
        if (end < 241) {
          before = end;
          await older;
        }
        const rows = Array.from(
          { length: Math.min(80, after ? 240 - after : end - 1) },
          (_, i) => {
            const ID = after ? after + i + 1 : end - i - 1;
            return {
              body: JSON.stringify({
                ID,
                Sender: "u1",
                Chat: "u1",
                Date: 1777777700 + ID * 40,
                Text: "Entry " + ID,
                Assets:
                  ID === 235 || ID === 159
                    ? [
                        {
                          Key: "test",
                          Kind: "Photos",
                          Mime: "image/jpeg",
                          Name: "Photo.jpg",
                        },
                      ]
                    : [],
              }),
              layout: { test: { Width: 720, Height: 460 } },
            };
          },
        );
        return r.fulfill({ json: rows });
      }
      const data = {
        "auth/setup": { needed: false },
        status,
        "archive/chats": [
          { id: "u1", title: "Scroll test", kind: "Private", count: 240 },
        ],
      };
      return r.fulfill({ json: data[path] ?? [] });
    });
    await page.goto(process.env.BASE_URL);
    await page.getByText("Scroll test").click();
    const scroller = page.locator(".history [data-virtuoso-scroller]");
    const last = page.locator(".lastRow");
    await expect(last).toBeInViewport();
    await page.waitForTimeout(250);
    const y = async (l) => l.evaluate((el) => el.getBoundingClientRect().top);
    const initial = await y(last);
    release();
    await page
      .locator(".history .visual img")
      .first()
      .evaluate((img) => img.decode());
    await page.waitForTimeout(350);
    const drift = Math.abs((await y(last)) - initial);
    console.log("Image shift", width, drift);
    expect.soft(drift).toBeLessThanOrEqual(2);
    await scroller.evaluate((el) => (el.scrollTop = 466));
    await page.waitForTimeout(350);
    const anchor = page.locator(".bubble").filter({ hasText: "Entry 175" });
    const top = await y(anchor);
    expect.soft(before).toBe(161);
    releasePage();
    await page.waitForTimeout(400);
    const shift = Math.abs((await y(anchor)) - top);
    console.log("Prepend shift", width, shift);
    expect(shift).toBeLessThanOrEqual(2);
    const down = page.getByRole("button", { name: "Jump to latest messages" });
    await expect(down).toBeVisible();
    if (width === 390) await page.locator(".mobile").click();
    await page.getByText("Message examples", { exact: true }).click();
    if (width === 390)
      await page.getByRole("button", { name: "Back to archive" }).click();
    await page.getByText("Scroll test").click();
    await expect(anchor).toBeInViewport();
    await page.waitForTimeout(300);
    expect(Math.abs((await y(anchor)) - top)).toBeLessThanOrEqual(2);
    await down.click();
    await expect(last).toBeInViewport();
    await expect(down).toHaveCount(0);
  });
}
