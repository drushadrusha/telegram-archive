import { test, expect } from "@playwright/test";
test("Live position, matching timestamps and automatic map previews", async ({
  page,
}) => {
  test.skip(!process.env.BASE_URL);
  await page.setViewportSize({ width: 1260, height: 790 });
  const status = { state: "ready", job: [], wait: 0 };
  const rows = Array.from({ length: 40 }, (_, i) => ({
    ID: i + 1,
    Sender: "u4",
    Date: 1712233500 + i * 50,
    Text: "Message " + (i + 1),
    Out: i % 2 === 0,
  }));
  rows[39] = {
    ...rows[39],
    Text: "",
    Location: {
      Title: "Ouchy",
      Address: "Lausanne, Switzerland",
      Lat: 46.5068,
      Long: 6.6264,
    },
  };
  let tiles = 0;
  await page.route("https://tileservers.com/**", (r) => {
    tiles++;
    return r.fulfill({ path: "../examples/lake.jpg" });
  });
  await page.route("**/api/**", (r) => {
    const path = new URL(r.request().url()).pathname.slice(5);
    if (path === "events")
      return r.fulfill({
        contentType: "text/event-stream",
        body: "data: " + JSON.stringify(status) + "\n\n",
      });
    const data = {
      "auth/setup": { needed: false },
      status,
      "telegram/dialogs": [
        { id: "u4", title: "Sam", kind: "Private" },
        { id: "u9", title: "Alex", kind: "Private" },
      ],
      "telegram/preview": rows,
    };
    return r.fulfill({ json: data[path] ?? [] });
  });
  await page.addInitScript(() => (localStorage.onlineMaps = "no"));
  await page.goto(process.env.BASE_URL);
  await page.getByRole("button", { name: "Telegram", exact: true }).click();
  await page.getByText("Sam", { exact: true }).click();
  const map = page.locator(".mapFrame");
  await page.screenshot({ path: "/tmp/archive-map.png" });
  const color = (el) => getComputedStyle(el).color;
  expect(await page.locator(".out .timestamp").first().evaluate(color)).toEqual(
    await page.locator(".bubble:not(.out) .timestamp").first().evaluate(color),
  );
  await expect(page.getByText("Load OpenStreetMap")).toHaveCount(0);
  await expect.poll(() => tiles).toBeGreaterThan(0);
  await expect(map.getByText(/© OpenStreetMap contributors/)).toBeVisible();
  await page.getByLabel("Zoom in").click();
  await expect(map.locator("img").first()).toHaveAttribute(
    "src",
    /tileservers\.com\/hot\/16\//,
  );
  const scroll = page.locator(".liveHistory");
  await scroll.evaluate((el) => (el.scrollTop = 423));
  const arrow = page.getByLabel("Jump to latest messages");
  await expect(arrow).toBeVisible();
  await page.getByText("Alex", { exact: true }).click();
  await expect(arrow).toHaveCount(0);
  await page.getByText("Sam", { exact: true }).click();
  await expect.poll(() => scroll.evaluate((el) => el.scrollTop)).toBe(423);
  await arrow.click();
  await expect(arrow).toHaveCount(0);
});
