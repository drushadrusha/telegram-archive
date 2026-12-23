import { useEffect, useRef } from "react";

type TelegramThemeParams = {
  bg_color?: string;
  secondary_bg_color?: string;
  section_bg_color?: string;
  section_separator_color?: string;
  text_color?: string;
  hint_color?: string;
  link_color?: string;
  accent_text_color?: string;
  button_color?: string;
  button_text_color?: string;
  destructive_text_color?: string;
};

type TelegramWebAppObj = {
  colorScheme?: "light" | "dark";
  themeParams?: TelegramThemeParams;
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
  if (!params && !scheme) return;
  const bg = params?.section_bg_color || params?.bg_color;
  const lum = parseHexLuminance(bg);
  const isDark = scheme === "dark" || (lum !== null && lum < 0.45);
  root.dataset.theme = isDark ? "Dark" : "Light";

  if (bg) root.style.setProperty("--panel", bg);
  if (params?.secondary_bg_color) {
    root.style.setProperty("--hover", params.secondary_bg_color);
  }
  if (params?.text_color) root.style.setProperty("--ink", params.text_color);
  if (params?.hint_color) root.style.setProperty("--dim", params.hint_color);

  const accent = params?.accent_text_color || params?.link_color || params?.button_color;
  if (accent) root.style.setProperty("--blue", accent);

  const btnBg = params?.button_color || accent;
  if (btnBg) {
    root.style.setProperty("--btn-bg", btnBg);
    root.style.setProperty(
      "--blue-hover",
      `color-mix(in srgb, ${btnBg} 88%, black)`,
    );
  }
  if (params?.button_text_color) {
    root.style.setProperty("--btn-text", params.button_text_color);
  }
  if (params?.destructive_text_color) {
    root.style.setProperty("--danger", params.destructive_text_color);
  }
  if (params?.section_separator_color) {
    root.style.setProperty("--edge", params.section_separator_color);
  } else {
    root.style.setProperty(
      "--edge",
      isDark ? "rgba(255, 255, 255, 0.08)" : "rgba(0, 0, 0, 0.08)",
    );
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
  }
  postWebViewEvent("web_app_setup_back_button", { is_visible: show });
}

function handleBackPressed() {
  const top = topVisibleBackEntry();
  top?.cb();
}

function ensureBackListener() {
  if (backListenerInstalled) return;
  backListenerInstalled = true;
  const wa = window.Telegram?.WebApp;
  wa?.BackButton?.onClick?.(handleBackPressed);
  window.addEventListener("message", (e: MessageEvent) => {
    let data = e.data;
    if (typeof data === "string") {
      try {
        data = JSON.parse(data);
      } catch {
        return;
      }
    }
    if (data?.eventType === "back_button_pressed") {
      handleBackPressed();
    }
  });
}

export function useTelegramWebAppTheme() {
  useEffect(() => {
    const wa = window.Telegram?.WebApp;
    wa?.ready?.();
    wa?.expand?.();
    postWebViewEvent("web_app_ready");
    postWebViewEvent("web_app_expand");
    postWebViewEvent("web_app_request_theme");

    const hashParams = readHashThemeParams();
    if (wa?.themeParams || wa?.colorScheme) {
      applyThemeParams(wa.themeParams, wa.colorScheme);
    } else if (hashParams) {
      applyThemeParams(hashParams);
    }

    const onTheme = () => applyThemeParams(wa?.themeParams, wa?.colorScheme);
    wa?.onEvent?.("themeChanged", onTheme);

    const onMessage = (e: MessageEvent) => {
      let data = e.data;
      if (typeof data === "string") {
        try {
          data = JSON.parse(data);
        } catch {
          return;
        }
      }
      if (
        data?.eventType === "theme_changed" &&
        data?.eventData?.theme_params
      ) {
        applyThemeParams(data.eventData.theme_params);
      }
    };
    window.addEventListener("message", onMessage);

    return () => {
      wa?.offEvent?.("themeChanged", onTheme);
      window.removeEventListener("message", onMessage);
    };
  }, []);
}

export function useTelegramMainButton(
  visible: boolean,
  text: string,
  busy: boolean,
  onClick: () => void,
) {
  const cbRef = useRef(onClick);
  cbRef.current = onClick;

  useEffect(() => {
    const wa = window.Telegram?.WebApp;
    const handler = () => cbRef.current();

    if (wa?.MainButton) {
      if (visible) {
        wa.MainButton.setText?.(text);
        wa.MainButton.show?.();
        if (busy) {
          wa.MainButton.disable?.();
          wa.MainButton.showProgress?.(false);
        } else {
          wa.MainButton.enable?.();
          wa.MainButton.hideProgress?.();
        }
        wa.MainButton.onClick?.(handler);
      } else {
        wa.MainButton.hide?.();
      }
    }

    postWebViewEvent("web_app_setup_main_button", {
      is_visible: visible,
      is_active: !busy,
      is_progress_visible: busy,
      text,
    });

    const onMessage = (e: MessageEvent) => {
      let data = e.data;
      if (typeof data === "string") {
        try {
          data = JSON.parse(data);
        } catch {
          return;
        }
      }
      if (data?.eventType === "main_button_pressed" && visible && !busy) {
        cbRef.current();
      }
    };
    window.addEventListener("message", onMessage);

    return () => {
      wa?.MainButton?.offClick?.(handler);
      window.removeEventListener("message", onMessage);
    };
  }, [visible, text, busy]);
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
