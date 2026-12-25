import { test, expect } from "@playwright/test";

const url = process.env.MINIAPP_URL;
test.skip(!url, "Set MINIAPP_URL to the /miniapp/ URL");
const colors = {
  bg_color: "#101010",
  section_bg_color: "#222222",
  secondary_bg_color: "#181818",
  header_bg_color: "#333333",
  bottom_bar_bg_color: "#444444",
  button_color: "#abcdef",
  button_text_color: "#111111",
  accent_text_color: "#bbbbff",
  text_color: "#ffffff",
  subtitle_text_color: "#aaaaaa",
  section_header_text_color: "#ffaa00",
};

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 560 });
  await page.route("**/api/**", (route) => {
    const path = new URL(route.request().url()).pathname.slice(5);
    if (path === "events")
      return route.fulfill({
        contentType: "text/event-stream",
        body: ": test\n\n",
      });
    return route.fulfill({
      json:
        {
          status: { state: "ready", job: [], wait: 0, error: "" },
          accounts: [
            {
              id: "main",
              label: "A long account name ".repeat(5),
              owner: "123",
            },
          ],
          "settings/app": { whisperUrl: "", autoTranscribe: false },
          "telegram/dialogs": [
            { id: "a", title: "A long chat title ".repeat(6), kind: "Group" },
          ],
          "stories/account": {
            stories: [{ id: 1, kind: "Photos", date: 1705100000 }],
            next: 0,
          },
        }[path] || [],
    });
  });
});

test("hash theme wins over local preference and optional colors reset", async ({
  page,
}) => {
  await page.addInitScript(() => {
    localStorage.theme = "Light";
  });
  await page.goto(
    url + "#tgWebAppThemeParams=" + encodeURIComponent(JSON.stringify(colors)),
  );
  await expect(page.locator("html")).toHaveAttribute("data-theme", "Dark");
  await expect(page.locator(".accountList")).toHaveCSS(
    "background-color",
    "rgb(34, 34, 34)",
  );
  await expect(page.locator(".appSticker svg")).toBeVisible();
  await page.locator(".accountItem").click();
  await expect(page.locator(".dialogTools")).toHaveCSS(
    "background-color",
    "rgb(51, 51, 51)",
  );
  await page.locator(".pickChat").click();
  await expect(page.locator(".scanBar")).toHaveCSS(
    "background-color",
    "rgb(68, 68, 68)",
  );
  await expect(page.locator(".primary")).toHaveCSS(
    "background-color",
    "rgb(171, 205, 239)",
  );
  await expect(page.locator(".primary")).toHaveCSS("color", "rgb(17, 17, 17)");
  await page.evaluate(() =>
    window.postMessage(
      {
        eventType: "theme_changed",
        eventData: { theme_params: { bg_color: "#ffffff" } },
      },
      "*",
    ),
  );
  await expect(page.locator("html")).toHaveAttribute("data-theme", "Light");
  await expect(page.locator(".importerPanel")).toHaveCSS(
    "background-color",
    "rgb(255, 255, 255)",
  );
  await expect(page.locator(".primary")).not.toHaveCSS(
    "background-color",
    "rgb(171, 205, 239)",
  );
});

test("SDK colors and safe area changes apply to settings", async ({ page }) => {
  await page.addInitScript((themeParams) => {
    window.listeners = {};
    window.Telegram = {
      WebApp: {
        themeParams,
        colorScheme: "dark",
        safeAreaInset: { top: 8 },
        onEvent(name, fn) {
          window.listeners[name] = fn;
        },
      },
    };
  }, colors);
  await page.goto(url + "?app=settings");
  await page.getByText("Transcription").click();
  await expect(page.locator("h2")).toHaveCSS("color", "rgb(255, 170, 0)");
  await page.getByRole("checkbox").click();
  await expect(page.getByRole("checkbox")).toHaveCSS("height", "24px");
  await expect(page.getByText("Save settings")).toBeVisible();
  await page.evaluate(() => {
    Object.assign(window.Telegram.WebApp, {
      themeParams: { bg_color: "#ffffff" },
      colorScheme: "light",
      contentSafeAreaInset: { top: 56 },
    });
    window.listeners.themeChanged();
    window.listeners.contentSafeAreaChanged();
  });
  await expect(page.locator("main")).toHaveCSS("padding-top", "64px");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "Light");
});

test("Web K handles selection in its own footer and closes it on back", async ({
  page,
}) => {
  await page.route("**/test-host", (r) =>
    r.fulfill({
      contentType: "text/html",
      body: '<iframe src="' + url + '"></iframe>',
    }),
  );
  await page.addInitScript((colors) => {
    if (parent !== window) return;
    window.buttons = {};
    window.send = (eventType, eventData) =>
      document
        .querySelector("iframe")
        .contentWindow.postMessage(
          JSON.stringify({ eventType, eventData }),
          "*",
        );
    addEventListener("message", (e) => {
      if (typeof e.data !== "string") return;
      const { eventType, eventData } = JSON.parse(e.data);
      if (eventType === "web_app_request_theme")
        window.send("theme_changed", { theme_params: colors });
      if (eventType === "web_app_setup_main_button")
        window.buttons.main = eventData;
      if (eventType === "web_app_setup_secondary_button")
        window.buttons.secondary = eventData;
    });
  }, colors);
  await page.goto(new URL("/test-host", url).href);
  const app = page.frameLocator("iframe");
  await app.locator(".accountItem").click();
  await app.locator(".pickChat").click();
  await expect
    .poll(() => page.evaluate(() => window.buttons.main?.color))
    .toBe(colors.button_color);
  await expect(app.locator(".scanBar")).toHaveCount(0);
  await page.evaluate(() => window.send("secondary_button_pressed"));
  await expect(app.locator(".pickChat")).toHaveAttribute(
    "aria-pressed",
    "false",
  );
  await app.locator(".pickChat").click();
  await page.evaluate(() => window.send("back_button_pressed"));
  await expect(app.locator(".accountItem")).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => window.buttons.main.is_visible))
    .toBe(false);
});

test("stories keep a local archive action without a Telegram host", async ({
  page,
}) => {
  await page.goto(url + "?app=stories");
  await page.locator(".accountItem").click();
  await page.getByRole("button", { name: "Select all" }).click();
  await expect(
    page.getByRole("button", { name: "Archive selected (1)" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Select none" }).click();
  await expect(page.locator(".storyBottomBar")).toHaveCount(0);
});

test("saved story tiles and previews send the Mini App header without cookies", async ({
  page,
}) => {
  const token = "test-miniapp-session";
  const media = [];
  const unauthorized = [];
  await page.route("**/api/stories", (r) =>
    r.fulfill({
      json: [
        {
          id: 3,
          kind: "Photos",
          date: 1705100000,
          key: "story-p123_w",
          saved: true,
        },
        {
          id: 2,
          kind: "Videos",
          date: 1705100000,
          key: "story-d456",
          saved: true,
        },
      ],
    }),
  );
  await page.route("**/api/media/**", async (r) => {
    const request = r.request();
    const { pathname, search } = new URL(request.url());
    if (
      request.headers()["x-archive-mauth"] !== token ||
      request.url().includes(token)
    ) {
      unauthorized.push(pathname);
      return r.fulfill({ status: 401, body: "Unauthorized" });
    }
    media.push(pathname + search);
    if (pathname.endsWith("story-d456") && !search)
      return r.fulfill({
        path: "../examples/dusk.mp4",
        contentType: "video/mp4",
      });
    return r.fulfill({
      path: "../examples/lake.jpg",
      contentType: "image/jpeg",
    });
  });
  await page.goto(url + "?app=stories&mauth=" + token);
  await page.locator(".accountItem").click();
  for (const id of [3, 2]) {
    await expect(
      page.getByLabel("Preview story " + id).locator("img"),
    ).toHaveJSProperty("complete", true);
    await expect
      .poll(() =>
        page
          .getByLabel("Preview story " + id)
          .locator("img")
          .evaluate((el) => el.naturalWidth),
      )
      .toBeGreaterThan(0);
  }
  expect(media).toContain("/api/media/story-d456?preview=image");
  expect(media).not.toContain("/api/media/story-d456");
  await page.getByLabel("Preview story 3").click();
  await expect(page.locator(".storyViewerMedia")).toHaveAttribute(
    "src",
    /^blob:/,
  );
  await expect
    .poll(() =>
      page.locator(".storyViewerMedia").evaluate((el) => el.naturalWidth),
    )
    .toBeGreaterThan(0);
  await page.getByLabel("Close preview").click();
  await page.getByLabel("Preview story 2").click();
  await expect(page.locator("video.storyViewerMedia")).toHaveAttribute(
    "src",
    /^blob:/,
  );
  await expect
    .poll(() =>
      page.locator("video.storyViewerMedia").evaluate((el) => el.videoWidth),
    )
    .toBeGreaterThan(0);
  expect(media).toContain("/api/media/story-d456");
  expect(unauthorized).toEqual([]);
});

test("an expired story session shows the sign-in recovery screen", async ({
  page,
}) => {
  await page.route("**/api/stories", (r) =>
    r.fulfill({
      json: [{ id: 2, kind: "Photos", key: "story-p123_w", date: 1705100000 }],
    }),
  );
  await page.route("**/api/media/**", (r) =>
    r.fulfill({ status: 401, body: "Unauthorized" }),
  );
  await page.goto(url + "?app=stories&mauth=expired");
  await page.locator(".accountItem").click();
  await expect(page.getByText(/session has expired/)).toBeVisible();
});

async function telegramBack(page) {
  await page.evaluate(() =>
    window.postMessage({ eventType: "back_button_pressed" }, "*"),
  );
}

for (const reducedMotion of ["no-preference", "reduce"]) {
  test(`settings slide reverses in place with motion ${reducedMotion}`, async ({
    page,
  }) => {
    await page.emulateMedia({ reducedMotion });
    // Freeze the two layers at the same instant, even on slow CI workers.
    await page.addInitScript(() => {
      const animate = Element.prototype.animate;
      Element.prototype.animate = function (...args) {
        const animation = animate.apply(this, args);
        if (this.classList.contains("sliderPage")) {
          animation.pause();
          animation.currentTime = 0;
        }
        return animation;
      };
    });
    await page.goto(url + "?app=settings");
    await page.getByText("Transcription").click();
    const layers = page.locator(".sliderPage");
    await expect(layers).toHaveCount(2);
    const snapshot = (fraction) =>
      layers.evaluateAll(
        (pages, fraction) =>
          pages.map((el) => {
            const [animation] = el.getAnimations();
            const { duration } = animation.effect.getTiming();
            animation.currentTime = duration * fraction;
            const style = getComputedStyle(el);
            return {
              duration,
              x: new DOMMatrix(style.transform).m41,
              opacity: Number(style.opacity),
            };
          }),
        fraction,
      );
    const reduced = reducedMotion === "reduce";
    const [menu, section] = await snapshot(0.35);
    expect(section.duration).toBe(reduced ? 150 : 300);
    if (reduced) {
      expect([menu.x, section.x]).toEqual([0, 0]);
      expect(section.opacity).toBeGreaterThan(0);
      expect(section.opacity).toBeLessThan(1);
    } else {
      expect(menu.x).toBeLessThan(0);
      expect(section.x).toBeGreaterThan(0);
      expect(menu.x * 4).toBeCloseTo(section.x - 320, 1);
    }
    await telegramBack(page);
    await expect(page.getByRole("navigation")).toBeVisible();
    const [leaving, returning] = await snapshot(0);
    expect(returning.duration).toBe(reduced ? 150 : 250);
    expect(returning.x).toBeCloseTo(menu.x, 1);
    expect(leaving.x).toBeCloseTo(section.x, 1);
    expect(leaving.opacity).toBeCloseTo(section.opacity, 2);
    await layers.evaluateAll((pages) =>
      pages.forEach((el) => el.getAnimations()[0].finish()),
    );
    await expect(layers).toHaveCount(1);
    await expect(page.getByRole("navigation")).toBeVisible();
  });
}

test("return to the same filtered chat list and scroll position", async ({
  page,
}) => {
  await page.route("**/api/telegram/dialogs", (route) =>
    route.fulfill({
      json: Array.from({ length: 35 }, (_, i) => ({
        id: String(i + 1),
        title: "Group " + i,
        kind: "Group",
        archived: 1,
      })),
    }),
  );
  await page.goto(url);
  await page.locator(".accountItem").click();
  const layers = page.locator(".sliderPage");
  const filter = page.getByLabel("Filter Telegram chats");
  await filter.selectOption("Backed up");
  await expect(layers).toHaveCount(1);
  await page.getByLabel("Search Telegram").fill("Group");
  const list = page.locator(".list");
  await list.evaluate((el) => (el.scrollTop = 1050));
  await expect(list).toHaveJSProperty("scrollTop", 1050);
  await expect(layers).toHaveCount(1);
  await page.locator(".chat").evaluateAll((buttons) => {
    const list = buttons[0].closest(".list");
    const middle = list.getBoundingClientRect().top + list.clientHeight / 2;
    buttons.find((b) => b.getBoundingClientRect().bottom > middle).click();
  });
  await expect(page.locator(".liveChatBar")).toBeVisible();
  await expect(layers).toHaveCount(1);
  await telegramBack(page);
  await expect(filter).toHaveValue("Backed up");
  await expect(page.getByLabel("Search Telegram")).toHaveValue("Group");
  await expect(list).toHaveJSProperty("scrollTop", 1050);
  await expect(layers).toHaveCount(1);
});

test("map tile presets and custom server URL can be tested and saved in settings", async ({
  page,
}) => {
  let savedPayload = null;
  let probedPayload = null;
  await page.route("**/api/settings/app", async (route) => {
    if (route.request().method() === "POST") {
      savedPayload = JSON.parse(route.request().postData() || "{}");
      return route.fulfill({
        json: {
          tiles: {
            provider: savedPayload.tileProvider,
            template:
              savedPayload.tileProvider === "custom"
                ? savedPayload.tileUrl + "/{z}/{x}/{y}.png"
                : "https://a.tile.opentopomap.org/{z}/{x}/{y}.png",
            maxZoom: 18,
            attribution: savedPayload.tileAttribution || "© Custom Tiles",
            attributionUrl: "https://www.openstreetmap.org/copyright",
          },
        },
      });
    }
    return route.fulfill({
      json: {
        whisperUrl: "",
        autoTranscribe: false,
        tileProvider: "tileservers",
        tileUrl: "",
        tileAttribution: "",
      },
    });
  });
  await page.route("**/api/settings/test-connection", async (route) => {
    probedPayload = JSON.parse(route.request().postData() || "{}");
    return route.fulfill({
      json: { ok: true, message: "HTTP 200 · image/png (12 ms)" },
    });
  });

  await page.goto(url + "?app=settings");
  await expect(page.getByRole("button", { name: /Map Tiles/ })).toContainText(
    "TileServers.com",
  );
  await page.getByText("Map Tiles").click();
  const defaultRadio = page.getByRole("radio", { name: /TileServers\.com/ });
  await expect(defaultRadio).toBeChecked();
  const radioBox = await defaultRadio.boundingBox();
  expect(Math.round(radioBox.width)).toBe(20);
  expect(Math.round(radioBox.height)).toBe(20);
  await page.getByText("CARTO Voyager").click();
  await expect(
    page.getByRole("radio", { name: /CARTO Voyager/ }),
  ).toBeChecked();

  await page.getByText("Custom server").click();
  await page
    .getByLabel("Tile server URL")
    .fill("https://tiles.example.com/basic");
  await page.getByLabel("Attribution (optional)").fill("© My Map Server");
  await page.getByRole("button", { name: "Test" }).click();
  await expect(page.getByText("HTTP 200 · image/png (12 ms)")).toBeVisible();
  expect(probedPayload).toEqual({
    key: "tiles",
    value: "https://tiles.example.com/basic",
  });

  await page.getByRole("button", { name: "Save settings" }).click();
  await expect(page.getByText("Settings saved")).toBeVisible();
  expect(savedPayload.tileProvider).toBe("custom");
  expect(savedPayload.tileUrl).toBe("https://tiles.example.com/basic");
  expect(savedPayload.tileAttribution).toBe("© My Map Server");
});

test("configured custom tile server and attribution render in chat location previews", async ({
  page,
}) => {
  let customTiles = 0;
  let osmTiles = 0;
  await page.route("https://tile.openstreetmap.org/**", (r) => {
    osmTiles++;
    return r.abort();
  });
  await page.route("https://tiles.example.test/v1/**", (r) => {
    customTiles++;
    return r.fulfill({
      path: "../examples/lake.jpg",
      contentType: "image/jpeg",
    });
  });
  await page.route("**/api/settings/tiles", (r) =>
    r.fulfill({
      json: {
        provider: "custom",
        template: "https://tiles.example.test/v1/{z}/{x}/{y}.png",
        maxZoom: 17,
        attribution: "© Example Self-Hosted Tiles",
        attributionUrl: "https://tiles.example.test",
      },
    }),
  );
  await page.route("**/api/telegram/preview*", (r) =>
    r.fulfill({
      json: [
        {
          ID: 1,
          Sender: "u4",
          Date: 1712233500,
          Text: "",
          Out: false,
          Location: {
            Title: "Ouchy",
            Address: "Lausanne, Switzerland",
            Lat: 46.5068,
            Long: 6.6264,
          },
        },
      ],
    }),
  );

  await page.goto(url);
  await page.locator(".accountItem").click();
  await page.locator(".chat").first().click();
  const map = page.locator(".mapFrame");
  await expect.poll(() => customTiles).toBeGreaterThan(0);
  expect(osmTiles).toBe(0);
  await expect(map.getByText("© Example Self-Hosted Tiles")).toBeVisible();
  await page.getByLabel("Zoom in").click();
  await expect(map.locator("img").first()).toHaveAttribute(
    "src",
    /tiles\.example\.test\/v1\/16\//,
  );
});
