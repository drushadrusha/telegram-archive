import { test, expect } from "@playwright/test";
for (const width of [1280, 390])
  test("Telegram sidebar " + width, async ({ page }) => {
    test.skip(!process.env.BASE_URL);
    const chats = [
      {
        id: "g1",
        title: "Weekend plans",
        kind: "Group",
        photo: "100",
        date: 1705100000,
        archived: 1,
        rank: 0,
        snippet: "Meet you at the station",
      },
      {
        id: "u4",
        title: "Alex Morgan",
        kind: "Private",
        date: 1705100000,
        rank: 1,
        snippet: "See you soon!",
      },
      {
        id: "c8",
        title: "Daily design digest",
        kind: "Channel",
        folder: 1,
        rank: 3,
        archived: 1,
        backup: "Incomplete",
        snippet: "This week in design",
      },
      {
        id: "u1",
        title: "Saved Messages",
        kind: "Private",
        rank: 2,
        snippet: "Photos",
      },
    ];
    const status = { state: "ready", revision: 1, job: [], wait: 0, error: "" };
    let scan, submitted;
    await page.setViewportSize({ width, height: 840 });
    await page.route("**/api/**", async (r) => {
      const url = new URL(r.request().url());
      const path = url.pathname.slice(5);
      if (path === "events")
        return r.fulfill({
          contentType: "text/event-stream",
          body: "data: " + JSON.stringify(status) + "\n\n",
        });
      if (path === "telegram/photo")
        return r.fulfill({ path: "../examples/lake.jpg" });
      if (path === "backups" && r.request().method() === "POST")
        submitted = r.request().postDataJSON();
      if (path === "scans") scan = r.request().postDataJSON();
      const data = {
        "auth/setup": { needed: false },
        scans: 1,
        backups: [
          {
            id: 1,
            state: "Awaiting confirmation",
            selected: JSON.stringify(["g1", "u4"]),
            created: 1705100001,
            estimate: JSON.stringify({
              count: 2,
              groups: [{ kind: "Videos", count: 2, size: 5000 }],
              total: 5000,
              required: 5000,
              saved: 0,
              free: 10000000,
              metadata: 0,
            }),
          },
        ],
        "scans/1/files": [
          {
            key: "d1",
            name: "Big clip.mp4",
            size: 4000,
            id: 2,
            title: "Weekend plans",
          },
          {
            key: "d2",
            name: "Small clip.mp4",
            size: 1000,
            id: 1,
            title: "Weekend plans",
          },
        ],
        status,
        "archive/chats": [chats[0]],
        "telegram/dialogs": chats,
        "telegram/preview": [
          {
            Chat: "g1",
            ID: 1,
            Date: 1705100000,
            Text: "Meet you at the station",
            Sender: "u4",
            Author: "Alex",
          },
          {
            Chat: "g1",
            ID: 2,
            Date: 1705100020,
            Text: "See you there",
            Sender: "u1",
            Out: true,
          },
        ],
        "archive/chats/g1/messages": [
          {
            body: JSON.stringify({
              ID: 7,
              Chat: "g1",
              Text: "Local record",
              Date: 1705100001,
              Sender: "u4",
              Author: "Alex",
            }),
          },
        ],
        members: { people: [] },
      };
      return r.fulfill({ json: data[path] ?? [] });
    });
    await page.goto(process.env.BASE_URL);
    const telegram = page.getByRole("button", {
      name: "Telegram",
      exact: true,
    });
    await telegram.click();
    const list = page.locator(".sidebar .dialogRow");
    await expect(list).toHaveCount(4);
    await expect(list.first()).toContainText("Backed up");
    await expect(list.nth(1)).toContainText("Not backed up");
    await expect(list.last()).toContainText("Incomplete");
    await list
      .first()
      .locator("img")
      .evaluate((img) => img.decode());
    await page.screenshot({ path: "/tmp/arc-dialogs" + width + ".png" });
    await page
      .getByLabel("Filter Telegram chats")
      .selectOption("Not backed up");
    await expect(list).toHaveCount(2);
    await page.getByLabel("Filter Telegram chats").selectOption("All chats");
    await list.first().locator(".chat").click();
    await expect(page.locator(".liveHistory")).toContainText("See you there");
    await page.screenshot({ path: "/tmp/arc-preview" + width + ".png" });
    expect(scan).toBeUndefined();
    await page.getByText("Open archive", { exact: true }).click();
    await expect(page.locator(".history")).toContainText("Local record");
    if (width < 730) await page.locator(".mobile").click();
    await telegram.click();
    await list.nth(1).locator(".pickChat").click();
    await page.getByPlaceholder("Search Telegram").fill("Weekend");
    await expect(list).toHaveCount(1);
    await list.first().locator(".pickChat").click();
    await page.getByText("Scan 2 selected").click();
    await expect.poll(() => scan?.chats).toEqual(["u4", "g1"]);
    const modal = page.getByRole("dialog");
    await modal.locator(".category summary").click();
    await expect(modal.locator(".fileLine").first()).toContainText(
      "Big clip.mp4",
    );
    await expect(modal.locator(".fileLine").last()).toContainText(
      "Small clip.mp4",
    );
    await expect(modal.getByText(/Start Backup/)).toBeVisible();
    const category = modal.getByRole("checkbox", { name: "Include Videos" });
    const big = modal.getByRole("checkbox", { name: "Include Big clip.mp4" });
    const start = modal.getByRole("button", { name: /Start Backup/ });
    await big.uncheck();
    await expect(start).toContainText("1,000 B");
    expect(await category.evaluate((el) => el.indeterminate)).toBe(true);
    await category.click();
    await expect(big).toBeChecked();
    await category.uncheck();
    await expect(start).toContainText("· 0 B");
    await big.check();
    await expect(start).toContainText("3.91 KiB");
    await page.screenshot({ path: "/tmp/selection" + width + ".png" });
    await start.click();
    await expect
      .poll(() => submitted)
      .toEqual({ id: 1, excludedKinds: ["Videos"], toggleKeys: ["d1"] });
    await page.keyboard.press("Escape");
    await expect(modal).toHaveCount(0);
    await expect(page.getByPlaceholder("Search Telegram")).toHaveValue(
      "Weekend",
    );
  });
