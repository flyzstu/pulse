import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { queryKeys, useServerSettings } from "@/api/hooks";
import type { SettingsResource, ThemeMode } from "@/api/types";
import { useLocalPrefs, type AccentScheme } from "@/stores/settings";

const THEME_CACHE_KEY = "pulse.theme-cache";

const SURFACE_COLORS: Record<AccentScheme, { light: string; dark: string }> = {
  green: { light: "#f7fbf2", dark: "#101410" },
  blue: { light: "#f9f9ff", dark: "#111318" },
};

function resolveDark(mode: ThemeMode): boolean {
  return mode === "dark" || (mode === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
}

function paint(mode: ThemeMode, accent: AccentScheme) {
  const dark = resolveDark(mode);
  const root = document.documentElement;
  root.classList.toggle("dark", dark);
  root.dataset.accent = accent;
  const color = SURFACE_COLORS[accent][dark ? "dark" : "light"];
  document
    .querySelectorAll('meta[name="theme-color"]')
    .forEach((m) => m.setAttribute("content", color));
}

/**
 * Theme comes from server settings (authoritative, shared across devices).
 * The last known server theme is cached locally so the first paint after a
 * reload stays correct even before the settings request resolves, and stays
 * sensible while the server is unreachable (falls back to system).
 */
export function useThemeEffect(): void {
  const qc = useQueryClient();
  const settingsQuery = useServerSettings();
  const serverTheme = settingsQuery.data?.theme;
  const accent = useLocalPrefs((s) => s.accent);

  useEffect(() => {
    const cached = (localStorage.getItem(THEME_CACHE_KEY) as ThemeMode | null) ?? "system";
    paint(serverTheme ?? cached, accent);
    if (serverTheme) localStorage.setItem(THEME_CACHE_KEY, serverTheme);
    if (!settingsQuery.isSuccess && !settingsQuery.isError) return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => {
      const current =
        qc.getQueryData<SettingsResource>(queryKeys.settings)?.theme ??
        (localStorage.getItem(THEME_CACHE_KEY) as ThemeMode | null) ??
        "system";
      paint(current, accent);
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [serverTheme, settingsQuery.isSuccess, settingsQuery.isError, qc, accent]);
}
