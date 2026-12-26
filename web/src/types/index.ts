import type { Density, LanguagePref, TimeFormat } from "@/stores/settings";

export type ConnectionStatus = "connecting" | "connected" | "disconnected";
export type { Density, LanguagePref, TimeFormat };
export type PushReasonKey = "noSupport" | "https" | "iosStandalone";
export type PermKey = "granted" | "denied" | "default" | "unsupported";
