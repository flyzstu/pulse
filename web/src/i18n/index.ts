import { useCallback, useEffect } from "react";
import { useLocalPrefs } from "@/stores/settings";
import { en, type TKey } from "./en";
import { zh } from "./zh";

export type { TKey };
export type Locale = "en" | "zh";

const dicts: Record<Locale, Record<string, string>> = { en, zh };

/** Browser language preference, resolved once per session. */
export function systemLocale(): Locale {
  const candidates = navigator.languages?.length ? navigator.languages : [navigator.language];
  for (const tag of candidates) {
    if (tag?.toLowerCase().startsWith("zh")) return "zh";
  }
  return "en";
}

/**
 * Returns the translate function bound to the current locale.
 * Preference comes from local prefs ("system" | "en" | "zh"); "system"
 * follows the browser language. Also keeps <html lang> in sync.
 */
type ExtractVars<S extends string> =
  S extends `${string}{${infer Var}}${infer Rest}`
    ? (Var extends "" | `${string} ${string}` ? never : Var) | ExtractVars<Rest>
    : never;

type VarsFor<K extends TKey> = [TKey] extends [K]
  ? [vars?: Record<string, string | number>]
  : [ExtractVars<(typeof en)[K]>] extends [never]
    ? []
    : [vars: Record<ExtractVars<(typeof en)[K]>, string | number>];

export function useT() {
  const pref = useLocalPrefs((s) => s.language);
  const locale: Locale = pref === "system" ? systemLocale() : pref;

  useEffect(() => {
    document.documentElement.lang = locale === "zh" ? "zh-CN" : "en";
  }, [locale]);

  return useCallback(
    <K extends TKey>(key: K, ...rest: VarsFor<K>): string => {
      let text: string = dicts[locale][key] ?? en[key];
      const vars = rest[0] as Record<string, string | number> | undefined;
      if (vars) {
        for (const [name, value] of Object.entries(vars)) {
          text = text.replace(new RegExp(`\\{${name}\\}`, "g"), String(value));
        }
      }
      return text;
    },
    [locale],
  );
}
