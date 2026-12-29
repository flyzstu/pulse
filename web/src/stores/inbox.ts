import { create } from "zustand";

export type InboxView = "unread" | "read" | "starred" | "archived";

/** Views the Sidebar links to via ?view= query param. */
export const SIDEBAR_VIEWS: ReadonlyArray<InboxView> = ["starred", "archived"];

export function isInboxView(value: string): value is InboxView {
  return value === "unread" || value === "read" || value === "starred" || value === "archived";
}

/**
 * Client-side Inbox view state only — the actual data lives in the
 * TanStack Query cache, driven by the REST API.
 */
interface InboxState {
  view: InboxView;
  search: string;
  channel: string; // channel slug or "all"
  priority: string; // Priority or "all"
  tag: string; // normalized tag or "all"
  selectedId: string | null;

  setView: (v: InboxView) => void;
  setSearch: (s: string) => void;
  setFilters: (patch: { channel?: string; priority?: string; tag?: string }) => void;
  clearFilters: () => void;
  select: (id: string | null) => void;
}

export const useInbox = create<InboxState>()((set) => ({
  view: "unread",
  search: "",
  channel: "all",
  priority: "all",
  tag: "all",
  selectedId: null,

  setView: (view) => set((s) => (s.view === view ? s : { view, selectedId: null })),
  setSearch: (search) => set({ search }),
  setFilters: (patch) => set(patch),
  clearFilters: () => set({ channel: "all", priority: "all", tag: "all" }),
  select: (selectedId) => set({ selectedId }),
}));
