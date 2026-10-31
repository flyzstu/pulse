import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { queryKeys, useServerSettings } from "@/api/hooks";
import type { ThemeMode } from "@/api/types";

const THEME_CACHE_KEY = "pulse.theme-cache";

function resolveDark(mode: ThemeMode): boolean {
  return mode === "dark" || (mode === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
}

function paint(mode: ThemeMode) {
  const dark = resolveDark(mode);
  document.documentElement.classList.toggle("dark", dark);
  document
    .querySelectorAll('meta[name="theme-color"]')
    .forEach((m) => m.setAttribute("content", dark ? "#0f1115" : "#f7f8fa"));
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

  useEffect(() => {
    const cached = (localStorage.getItem(THEME_CACHE_KEY) as ThemeMode | null) ?? "system";
    paint(serverTheme ?? cached);
    if (serverTheme) localStorage.setItem(THEME_CACHE_KEY, serverTheme);
    if (!settingsQuery.isSuccess && !settingsQuery.isError) return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => {
      const current =
        (qc.getQueryData<ThemeMode>(queryKeys.settings) as ThemeMode | undefined) ??
        (localStorage.getItem(THEME_CACHE_KEY) as ThemeMode | null) ??
        "system";
      paint(current);
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [serverTheme, settingsQuery.isSuccess, settingsQuery.isError, qc]);
}
