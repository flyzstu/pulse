import { create } from "zustand";

export type InboxView = "unread" | "read" | "starred" | "archived";

/**
 * Client-side Inbox view state only — the actual data lives in the
 * TanStack Query cache, driven by the REST API.
 */
interface InboxState {
  view: InboxView;
  search: string;
  channel: string; // channel slug or "all"
  priority: string; // Priority or "all"
  sourceId: string; // source UUID or "all"
  selectedId: string | null;

  setView: (v: InboxView) => void;
  setSearch: (s: string) => void;
  setFilters: (patch: { channel?: string; priority?: string; sourceId?: string }) => void;
  clearFilters: () => void;
  select: (id: string | null) => void;
}

export const useInbox = create<InboxState>()((set) => ({
  view: "unread",
  search: "",
  channel: "all",
  priority: "all",
  sourceId: "all",
  selectedId: null,

  setView: (view) => set({ view }),
  setSearch: (search) => set({ search }),
  setFilters: (patch) => set(patch),
  clearFilters: () => set({ channel: "all", priority: "all", sourceId: "all" }),
  select: (selectedId) => set({ selectedId }),
}));
