import { create } from "zustand";
import { persist } from "zustand/middleware";

export type Density = "comfortable" | "compact";
export type TimeFormat = "auto" | "12h" | "24h";
export type LanguagePref = "system" | "en" | "zh";
export type AccentScheme = "green" | "blue";

/**
 * Device-local UI preferences.
 *
 * Server-side settings (theme, default_channel, push_enabled, quiet_hours)
 * live in the /api/v1/settings resource and are handled via query hooks —
 * these prefs are per-browser only and never pretend to be server state.
 */
interface LocalPrefsState {
  language: LanguagePref;
  density: Density;
  timeFormat: TimeFormat;
  markReadOnOpen: boolean;
  accent: AccentScheme;
  update: (patch: Partial<Omit<LocalPrefsState, "update">>) => void;
}

const defaults = {
  language: "system" as LanguagePref,
  density: "comfortable" as Density,
  timeFormat: "auto" as TimeFormat,
  markReadOnOpen: true,
  accent: "green" as AccentScheme,
};

export const useLocalPrefs = create<LocalPrefsState>()(
  persist(
    (set) => ({
      ...defaults,
      update: (patch) => set(patch),
    }),
    { name: "pulse.local-prefs" },
  ),
);
