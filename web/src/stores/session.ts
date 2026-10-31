import { create } from "zustand";
import { setUnauthorizedHandler } from "@/api/client";
import { getSession, logout as apiLogout, type SessionInfo } from "@/api/session";

export type SessionPhase = "checking" | "authenticated" | "unauthenticated" | "unreachable";

interface SessionState {
  phase: SessionPhase;
  session: SessionInfo | null;
  /** Error message when the phase is `unreachable`. */
  reachabilityError: string | null;
  check: () => Promise<void>;
  logout: () => Promise<void>;
}

/**
 * Session gate. The contract has no login endpoint: a session is established
 * out-of-band by the deployment, and the app only observes its state.
 */
export const useSession = create<SessionState>()((set) => {
  // 401 responses anywhere in the app flip the gate.
  setUnauthorizedHandler(() => {
    set({ phase: "unauthenticated", session: null });
  });

  return {
    phase: "checking",
    session: null,
    reachabilityError: null,

    check: async () => {
      set({ phase: "checking" });
      try {
        const session = await getSession();
        set({ session, phase: session.authenticated ? "authenticated" : "unauthenticated", reachabilityError: null });
      } catch (e) {
        if (e instanceof Error && e.name === "PulseApiError" && (e as unknown as { status: number }).status === 401) {
          set({ phase: "unauthenticated", session: null, reachabilityError: null });
        } else {
          set({
            phase: "unreachable",
            session: null,
            reachabilityError: e instanceof Error ? e.message : "Unknown error",
          });
        }
      }
    },

    logout: async () => {
      try {
        await apiLogout();
      } finally {
        set({ phase: "unauthenticated", session: null });
      }
    },
  };
});
