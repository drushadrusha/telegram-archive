import { DepartingPage } from "./pageSlider";
import {
  createContext,
  useContext,
  useState,
  useEffect,
  useLayoutEffect,
  useRef,
} from "react";

const themeKeys = [
  "bg_color",
  "secondary_bg_color",
  "section_bg_color",
  "header_bg_color",
  "bottom_bar_bg_color",
  "section_separator_color",
  "section_header_text_color",
  "text_color",
  "hint_color",
  "subtitle_text_color",
  "link_color",
  "accent_text_color",
  "button_color",
  "button_text_color",
  "destructive_text_color",
] as const;
type TelegramThemeParams = Partial<Record<(typeof themeKeys)[number], string>>;
type Insets = Record<"top" | "right" | "bottom" | "left", number>;

type TelegramWebAppObj = {
  colorScheme?: "light" | "dark";
  themeParams?: TelegramThemeParams;
  safeAreaInset?: Insets;
  contentSafeAreaInset?: Insets;
  ready?: () => void;
  expand?: () => void;
  close?: () => void;
  BackButton?: {
    show?: () => void;
    hide?: () => void;
    onClick?: (cb: () => void) => void;
    offClick?: (cb: () => void) => void;
  };
  MainButton?: {
    setText?: (text: string) => void;
    show?: () => void;
    hide?: () => void;
    enable?: () => void;
    disable?: () => void;
    showProgress?: (leaveActive?: boolean) => void;
    hideProgress?: () => void;
    onClick?: (cb: () => void) => void;
    offClick?: (cb: () => void) => void;
  };
  onEvent?: (event: string, cb: () => void) => void;
  offEvent?: (event: string, cb: () => void) => void;
};

declare global {
  interface Window {
    Telegram?: { WebApp?: TelegramWebAppObj };
  }
}

function postWebViewEvent(eventType: string, eventData: unknown = {}) {
  try {
    if (window.parent && window.parent !== window) {
      window.parent.postMessage(JSON.stringify({ eventType, eventData }), "*");
    }
  } catch {
    // Ignore cross-origin frame restrictions outside Telegram Web.
  }
}

function readWebViewEvent(e: MessageEvent) {
  if (e.source !== window.parent) return;
  try {
    return typeof e.data === "string" ? JSON.parse(e.data) : e.data;
  } catch {
    // Ignore unrelated messages from the host.
    return;
  }
}

function parseHexLuminance(hex?: string): number | null {
  if (!hex) return null;
  const clean = hex.trim().replace(/^#/, "");
  if (clean.length !== 6) return null;
  const r = parseInt(clean.slice(0, 2), 16) / 255;
  const g = parseInt(clean.slice(2, 4), 16) / 255;
  const b = parseInt(clean.slice(4, 6), 16) / 255;
  if ([r, g, b].some((v) => Number.isNaN(v))) return null;
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function readHashThemeParams(): TelegramThemeParams | undefined {
  try {
    const hash = location.hash.replace(/^#/, "");
    if (!hash) return undefined;
    const raw = new URLSearchParams(hash).get("tgWebAppThemeParams");
    if (!raw) return undefined;
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === "object") {
      return parsed as TelegramThemeParams;
    }
  } catch {
    // Ignore malformed hash params.
  }
  return undefined;
}

function applyThemeParams(
  params?: TelegramThemeParams,
  scheme?: "light" | "dark",
) {
  const root = document.documentElement;
  // Each theme is a complete snapshot. Drop optional colors from the old one.
  for (const key of themeKeys) {
    const name = "--tg-theme-" + key.replaceAll("_", "-");
    const value = params?.[key];
    if (typeof value === "string" && /^#[0-9a-f]{6}$/i.test(value)) {
      root.style.setProperty(name, value);
    } else {
      root.style.removeProperty(name);
    }
  }
  const bg =
    root.style.getPropertyValue("--tg-theme-bg-color") ||
    root.style.getPropertyValue("--tg-theme-section-bg-color");
  const lum = parseHexLuminance(bg);
  if (scheme) root.dataset.theme = scheme === "dark" ? "Dark" : "Light";
  else if (lum !== null) root.dataset.theme = lum < 0.5 ? "Dark" : "Light";
  else root.dataset.theme = localStorage.theme || "System";
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", getComputedStyle(root).backgroundColor);
}

function applyInsets(area: "safe" | "content-safe", insets?: Insets) {
  if (!insets) return;
  for (const edge of ["top", "right", "bottom", "left"] as const) {
    const px = insets[edge];
    if (Number.isFinite(px) && px >= 0) {
      document.documentElement.style.setProperty(
        `--tg-${area}-area-inset-${edge}`,
        px + "px",
      );
    }
  }
}

export function isEmbeddedInTelegram(): boolean {
  if (window.Telegram?.WebApp) return true;
  try {
    return window.parent !== window;
  } catch {
    return true;
  }
}

export function telegramClose() {
  const wa = window.Telegram?.WebApp;
  if (wa?.close) {
    wa.close();
    return;
  }
  postWebViewEvent("web_app_close");
}

// LIFO stack so nested screens/modals own Telegram's single BackButton cleanly
// without double-firing parent handlers.
type BackEntry = {
  id: symbol;
  visible: boolean;
  cb: () => void;
};

const backStack: BackEntry[] = [];
let backListenerInstalled = false;

function topVisibleBackEntry(): BackEntry | undefined {
  for (let i = backStack.length - 1; i >= 0; i--) {
    if (backStack[i].visible) return backStack[i];
  }
  return undefined;
}

function syncBackButton() {
  const wa = window.Telegram?.WebApp;
  const top = topVisibleBackEntry();
  const show = Boolean(top);
  if (wa?.BackButton) {
    if (show) wa.BackButton.show?.();
    else wa.BackButton.hide?.();
  } else postWebViewEvent("web_app_setup_back_button", { is_visible: show });
}

function handleBackPressed() {
  const top = topVisibleBackEntry();
  top?.cb();
}

function ensureBackListener() {
  if (backListenerInstalled) return;
  backListenerInstalled = true;
  const wa = window.Telegram?.WebApp;
  if (wa?.BackButton?.onClick) {
    wa.BackButton.onClick(handleBackPressed);
    return;
  }
  window.addEventListener("message", (e: MessageEvent) => {
    const data = readWebViewEvent(e);
    if (data?.eventType === "back_button_pressed") {
      handleBackPressed();
    }
  });
}

// A theme response confirms the Web K bridge. Keep local controls in a
// standalone browser or an iframe without Telegram's button bar.
export const TelegramHost = createContext<TelegramThemeParams | null>(null);

export function useTelegramWebAppTheme() {
  const [host, setHost] = useState<TelegramThemeParams | null>(null);
  useLayoutEffect(() => {
    const wa = window.Telegram?.WebApp;
    const onTheme = () => applyThemeParams(wa?.themeParams, wa?.colorScheme);
    const onSafeArea = () => applyInsets("safe", wa?.safeAreaInset);
    const onContentArea = () =>
      applyInsets("content-safe", wa?.contentSafeAreaInset);
    applyThemeParams(
      { ...readHashThemeParams(), ...wa?.themeParams },
      wa?.colorScheme,
    );
    if (wa?.MainButton?.onClick) setHost(wa.themeParams ?? {});
    onSafeArea();
    onContentArea();
    wa?.onEvent?.("themeChanged", onTheme);
    wa?.onEvent?.("safeAreaChanged", onSafeArea);
    wa?.onEvent?.("contentSafeAreaChanged", onContentArea);

    const onMessage = (e: MessageEvent) => {
      const data = readWebViewEvent(e);
      const payload = data?.eventData;
      if (data?.eventType === "theme_changed" && payload?.theme_params) {
        applyThemeParams(payload.theme_params, wa?.colorScheme);
        if (window.parent !== window && !wa?.MainButton) {
          setHost(payload.theme_params);
        }
      } else if (data?.eventType === "safe_area_changed") {
        applyInsets("safe", payload);
      } else if (data?.eventType === "content_safe_area_changed") {
        applyInsets("content-safe", payload);
      }
    };
    window.addEventListener("message", onMessage);
    postWebViewEvent("web_app_request_theme");
    postWebViewEvent("web_app_request_safe_area");
    postWebViewEvent("web_app_request_content_safe_area");
    if (wa?.ready) wa.ready();
    else postWebViewEvent("web_app_ready");
    if (wa?.expand) wa.expand();
    else postWebViewEvent("web_app_expand");

    return () => {
      wa?.offEvent?.("themeChanged", onTheme);
      wa?.offEvent?.("safeAreaChanged", onSafeArea);
      wa?.offEvent?.("contentSafeAreaChanged", onContentArea);
      window.removeEventListener("message", onMessage);
    };
  }, []);
  return host;
}

export function useTelegramMainButton(
  visible: boolean,
  text: string,
  busy: boolean,
  onClick: () => void,
  secondary?: { text: string; onClick: () => void },
) {
  const host = useContext(TelegramHost);
  const departing = useContext(DepartingPage);
  const cbRef = useRef(onClick);
  cbRef.current = onClick;
  const secondaryRef = useRef(secondary);
  secondaryRef.current = secondary;
  const secondaryText = secondary?.text;
  const sdkButton = window.Telegram?.WebApp?.MainButton;

  useEffect(() => {
    if (!host || !visible || departing) return;
    const handler = () => {
      if (!busy) cbRef.current();
    };
    if (sdkButton) {
      sdkButton.setText?.(text);
      sdkButton.show?.();
      if (busy) {
        sdkButton.disable?.();
        sdkButton.showProgress?.(false);
      } else {
        sdkButton.enable?.();
        sdkButton.hideProgress?.();
      }
      sdkButton.onClick?.(handler);
      return () => {
        sdkButton.offClick?.(handler);
        sdkButton.hide?.();
      };
    }
    postWebViewEvent("web_app_setup_main_button", {
      is_visible: true,
      is_active: !busy,
      is_progress_visible: busy,
      color: host.button_color,
      text_color: host.button_text_color,
      text,
    });
    if (secondaryText) {
      postWebViewEvent("web_app_setup_secondary_button", {
        is_visible: true,
        is_active: !busy,
        is_progress_visible: false,
        position: "left",
        text: secondaryText,
        color: host.secondary_bg_color || host.bg_color,
        text_color:
          host.accent_text_color || host.link_color || host.text_color,
      });
    }
    const onMessage = (e: MessageEvent) => {
      if (busy) return;
      const data = readWebViewEvent(e);
      if (data?.eventType === "main_button_pressed") handler();
      if (data?.eventType === "secondary_button_pressed")
        secondaryRef.current?.onClick();
    };
    window.addEventListener("message", onMessage);
    return () => {
      window.removeEventListener("message", onMessage);
      postWebViewEvent("web_app_setup_main_button", {
        is_visible: false,
        text: "",
      });
      if (secondaryText)
        postWebViewEvent("web_app_setup_secondary_button", {
          is_visible: false,
          text: "",
        });
    };
  }, [host, visible, departing, text, busy, secondaryText, sdkButton]);
  return { nativeMain: !!host, nativeSecondary: !!host && !sdkButton };
}

export function useTelegramBackButton(onBack: () => void, visible = true) {
  const cbRef = useRef(onBack);
  cbRef.current = onBack;

  useEffect(() => {
    ensureBackListener();
    const id = Symbol("back-button");
    const entry: BackEntry = {
      id,
      visible,
      cb: () => cbRef.current(),
    };
    backStack.push(entry);
    syncBackButton();

    return () => {
      const idx = backStack.findIndex((item) => item.id === id);
      if (idx !== -1) backStack.splice(idx, 1);
      syncBackButton();
    };
  }, [visible]);
}
