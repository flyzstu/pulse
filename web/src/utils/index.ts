import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

const COMPACT_UNITS: Array<[number, string]> = [
  [60, "s"],
  [3600, "m"],
  [86400, "h"],
];

/** "just now" / "3m" / "2h" / "5d" / "Mar 3" — quiet and glanceable. */
export function timeAgo(iso: string, now = Date.now()): string {
  const t = new Date(iso).getTime();
  const diff = Math.max(0, Math.floor((now - t) / 1000));
  if (diff < 45) return "just now";
  for (let i = 0; i < COMPACT_UNITS.length; i++) {
    const [limit, unit] = COMPACT_UNITS[i];
    const prev = i === 0 ? 1 : COMPACT_UNITS[i - 1][0];
    if (diff < limit) return `${Math.floor(diff / prev)}${unit}`;
  }
  const days = Math.floor(diff / 86400);
  if (days < 7) return `${days}d`;
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export function formatDateTime(iso: string, format: "auto" | "12h" | "24h" = "auto"): string {
  const d = new Date(iso);
  const sameYear = d.getFullYear() === new Date().getFullYear();
  const opts: Intl.DateTimeFormatOptions = {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    hour12: format === "auto" ? undefined : format === "12h",
  };
  if (!sameYear) opts.year = "numeric";
  return d.toLocaleString(undefined, opts);
}

export function formatClock(iso: string, format: "auto" | "12h" | "24h" = "auto"): string {
  return new Date(iso).toLocaleTimeString(undefined, {
    hour: "numeric",
    minute: "2-digit",
    hour12: format === "auto" ? undefined : format === "12h",
  });
}

export function isToday(iso: string, now = Date.now()): boolean {
  const d = new Date(iso);
  const n = new Date(now);
  return (
    d.getFullYear() === n.getFullYear() && d.getMonth() === n.getMonth() && d.getDate() === n.getDate()
  );
}

export function relativeFromNow(iso: string, now = Date.now()): string {
  const diff = Date.parse(iso) - now; // future or past
  const abs = Math.abs(diff);
  const units: Array<[number, string]> = [
    [1000, "s"],
    [60_000, "min"],
    [3_600_000, "h"],
    [86_400_000, "d"],
  ];
  let value = abs;
  let unit = "s";
  for (const [limit, name] of units) {
    if (abs >= limit) {
      value = Math.floor(abs / limit);
      unit = name;
    }
  }
  const word = diff >= 0 ? "in" : "ago";
  return unit === "s" ? (diff >= 0 ? "now" : "just now") : `${word} ${value} ${unit}`;
}

export function truncate(text: string, max = 80): string {
  return text.length <= max ? text : text.slice(0, max - 1).trimEnd() + "…";
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

export function uid(prefix = "id"): string {
  return `${prefix}_${Math.random().toString(36).slice(2, 8)}${Date.now().toString(36).slice(-4)}`;
}
