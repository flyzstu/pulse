import { create } from "zustand";

export interface Toast {
  id: number;
  message: string;
  tone: "default" | "success" | "error";
  action?: { label: string; onClick: () => void };
}

interface ToastState {
  toasts: Toast[];
  push: (message: string, opts?: Partial<Omit<Toast, "id" | "message">>) => void;
  dismiss: (id: number) => void;
}

let nextId = 1;

export const useToasts = create<ToastState>()((set) => ({
  toasts: [],
  push: (message, opts) => {
    const id = nextId++;
    const toast: Toast = { id, message, tone: opts?.tone ?? "default", action: opts?.action };
    set((s) => ({ toasts: [...s.toasts.slice(-2), toast] }));
    window.setTimeout(() => {
      set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) }));
    }, opts?.tone === "error" ? 5000 : 2600);
  },
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
}));

export function toast(message: string, opts?: Partial<Omit<Toast, "id" | "message">>) {
  useToasts.getState().push(message, opts);
}
