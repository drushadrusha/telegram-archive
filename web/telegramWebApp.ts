import { useEffect, useRef } from "react";

type TelegramThemeParams = {
  bg_color?: string;
  secondary_bg_color?: string;
  text_color?: string;
  hint_color?: string;
  link_color?: string;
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
      window.parent.postMessage(
        JSON.stringify({ eventType, eventData }),
        "*",
      );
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

function applyThemeParams(
  params?: TelegramThemeParams,
  scheme?: "light" | "dark",
) {
  const root = document.documentElement;
  if (!params && !scheme) return;
  const lum = parseHexLuminance(params?.bg_color);
  const isDark = scheme === "dark" || (lum !== null && lum < 0.45);
  root.dataset.theme = isDark ? "Dark" : "Light";
  if (params?.bg_color) root.style.setProperty("--panel", params.bg_color);
  if (params?.secondary_bg_color)
    root.style.setProperty("--hover", params.secondary_bg_color);
  if (params?.text_color) root.style.setProperty("--ink", params.text_color);
  if (params?.hint_color) root.style.setProperty("--dim", params.hint_color);
  if (params?.link_color) root.style.setProperty("--blue", params.link_color);
  if (params?.destructive_text_color)
    root.style.setProperty("--danger", params.destructive_text_color);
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

export function useTelegramWebAppTheme() {
  useEffect(() => {
    const wa = window.Telegram?.WebApp;
    wa?.ready?.();
    wa?.expand?.();
    postWebViewEvent("web_app_ready");
    postWebViewEvent("web_app_expand");
    postWebViewEvent("web_app_request_theme");

    if (wa?.themeParams || wa?.colorScheme) {
      applyThemeParams(wa.themeParams, wa.colorScheme);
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
      if (data?.eventType === "theme_changed" && data?.eventData?.theme_params) {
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

export function useTelegramBackButton(onBack: () => void) {
  const cbRef = useRef(onBack);
  cbRef.current = onBack;

  useEffect(() => {
    const wa = window.Telegram?.WebApp;
    const handler = () => cbRef.current();
    wa?.BackButton?.show?.();
    wa?.BackButton?.onClick?.(handler);
    postWebViewEvent("web_app_setup_back_button", { is_visible: true });

    const onMessage = (e: MessageEvent) => {
      let data = e.data;
      if (typeof data === "string") {
        try {
          data = JSON.parse(data);
        } catch {
          return;
        }
      }
      if (data?.eventType === "back_button_pressed") {
        cbRef.current();
      }
    };
    window.addEventListener("message", onMessage);

    return () => {
      wa?.BackButton?.offClick?.(handler);
      wa?.BackButton?.hide?.();
      postWebViewEvent("web_app_setup_back_button", { is_visible: false });
      window.removeEventListener("message", onMessage);
    };
  }, []);
}
