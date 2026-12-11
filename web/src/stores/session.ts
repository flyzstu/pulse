import { create } from "zustand";
import { setUnauthorizedHandler } from "@/api/client";
import {
  getAuthInfo,
  getSession,
  logout as apiLogout,
  type AuthInfo,
  type SessionInfo,
} from "@/api/session";
import { useRealtime } from "@/websocket/client";
import { useInbox } from "@/stores/inbox";
import { unsubscribeCurrentDevice } from "@/push/service";

export type SessionPhase = "checking" | "authenticated" | "unauthenticated" | "unreachable";

interface SessionState {
  phase: SessionPhase;
  session: SessionInfo | null;
  /** How this deployment signs users in. */
  authMode: AuthInfo["mode"] | null;
  /** OIDC login entry point, when authMode is "oidc". */
  loginUrl: string | null;
  /** Error message when the phase is `unreachable`. */
  reachabilityError: string | null;
  check: () => Promise<void>;
  logout: () => Promise<void>;
}

const AUTH_MODE_FALLBACK: AuthInfo = { mode: "token", login_url: "" };

/**
 * Shared-device hygiene: wipe the SW runtime caches (message bodies, images)
 * and the react-query memory cache so the next user of this browser profile
 * can never read the previous account's data — online or off.
 */
async function purgeUserData(): Promise<void> {
  // User-scoped localStorage keys — the next account must never see them.
  try {
    for (const key of ["pulse.last_sequence", "pulse.theme-cache", "pulse.local-prefs"]) {
      localStorage.removeItem(key);
    }
  } catch {
    // Storage unavailable or already gone.
  }
  // Reset the realtime engine so a subsequent user never resumes with the
  // previous account's applied sequence or seen-event set.
  try {
    useRealtime.getState().reset();
  } catch {
    // Engine unavailable.
  }
  // Reset inbox store state (selection, search, filters).
  try {
    useInbox.setState({ view: "unread", search: "", channel: "all", priority: "all", selectedId: null });
  } catch {
    // Store unavailable.
  }
  try {
    if ("caches" in window) {
      for (const name of await caches.keys()) {
        if (name === "pulse-api" || name === "pulse-images") await caches.delete(name);
      }
    }
  } catch {
    // Storage unavailable or already gone.
  }
  try {
    // Dynamic import: providers.tsx imports this store (cycle otherwise).
    const { queryClient } = await import("@/app/providers");
    queryClient.clear();
  } catch {
    // Nothing to clear.
  }
}

/**
 * Session gate. The deployment decides how sign-in happens:
 * - `oidc`: the app redirects to the backend's /api/v1/auth/login endpoint;
 * - `token`: a session cookie was established out-of-band (development).
 */
export const useSession = create<SessionState>()((set, get) => {
  // 401 responses anywhere in the app flip the gate.
  setUnauthorizedHandler(() => {
    set({ phase: "unauthenticated", session: null });
    void purgeUserData();
    void getAuthInfo()
      .then((info) => set({ authMode: info.mode, loginUrl: info.login_url || null }))
      .catch(() => undefined);
  });

  return {
    phase: "checking",
    session: null,
    authMode: null,
    loginUrl: null,
    reachabilityError: null,

    check: async () => {
      set({ phase: "checking" });
      const authInfoPromise = getAuthInfo().catch(() => AUTH_MODE_FALLBACK);
      try {
        const session = await getSession();
        const authInfo = await authInfoPromise;
        set({
          session,
          phase: session.authenticated ? "authenticated" : "unauthenticated",
          authMode: authInfo.mode,
          loginUrl: authInfo.login_url || null,
          reachabilityError: null,
        });
      } catch (e) {
        if (e instanceof Error && e.name === "PulseApiError" && (e as unknown as { status: number }).status === 401) {
          const authInfo = await authInfoPromise;
          set({
            phase: "unauthenticated",
            session: null,
            authMode: authInfo.mode,
            loginUrl: authInfo.login_url || null,
            reachabilityError: null,
          });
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
      // Best-effort: drop this device's Web Push subscription before the
      // session dies — explicit logout only, never on transient 401s.
      try {
        await unsubscribeCurrentDevice();
      } catch {
        // Push flow unavailable — continue logout.
      }
      if (get().authMode === "oidc") {
        // Purge before the hard redirect — this page dies afterwards.
        await purgeUserData();
        set({ phase: "unauthenticated", session: null });
        // Revokes the local session and performs RP-initiated logout at the IdP.
        window.location.assign("/api/v1/auth/logout");
        return;
      }
      try {
        await apiLogout();
      } finally {
        set({ phase: "unauthenticated", session: null });
        void purgeUserData();
      }
    },
  };
});
