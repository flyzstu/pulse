import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { RouterProvider } from "react-router";
import { useEffect } from "react";
import { TooltipProvider, Toaster } from "@/components/ui/primitives";
import { router } from "@/app/router";
import { useThemeEffect } from "@/hooks/useThemeEffect";
import { useSession } from "@/stores/session";
import { useChannels, queryKeys } from "@/api/hooks";
import { setRealtimeEventHandler, setRealtimeResyncHandler, useRealtime } from "@/websocket/client";
import { useT } from "@/i18n";
import type { WsServerEvent } from "@/api/types";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, refetchOnWindowFocus: true, refetchOnReconnect: true },
    mutations: { retry: 0 },
  },
});

/**
 * Session gate: connect / signed-out / unreachable / authenticated.
 * Realtime and data hooks only mount in the authenticated tree.
 */
export function Providers() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeBinding />
      <TooltipProvider>
        <SessionGate />
        <Toaster />
      </TooltipProvider>
    </QueryClientProvider>
  );
}

/** Theme needs the query cache (server settings), so it mounts inside the provider. */
function ThemeBinding() {
  useThemeEffect();
  return null;
}

function SessionGate() {
  const phase = useSession((s) => s.phase);
  const check = useSession((s) => s.check);
  const reachabilityError = useSession((s) => s.reachabilityError);
  const t = useT();

  useEffect(() => {
    void check();
  }, [check]);

  if (phase === "checking") {
    return (
      <div className="flex h-dvh items-center justify-center bg-bg text-ink-secondary">
        <div className="flex flex-col items-center gap-3">
          <span className="inline-block size-5 animate-spin rounded-full border-2 border-line-strong border-t-brand" />
          {t("auth.checking")}
        </div>
      </div>
    );
  }

  if (phase === "unauthenticated" || phase === "unreachable") {
    const unreachable = phase === "unreachable";
    // SSO edge auth (Authelia): anyone who reaches this gate signed in at the
    // edge, so bounce through the session bridge automatically. The
    // sessionStorage flag runs the redirect at most once per tab — if the
    // bridge still yields no usable session we show the manual screen (SSO
    // button) instead of looping. Logout keeps the flag set, so signing out
    // stays on the manual screen; recovery from a revoked session is the
    // SSO button, never an automatic redirect.
    let bridgeTried: boolean;
    try {
      bridgeTried = window.sessionStorage.getItem("pulse.bridge_tried") === "1";
    } catch {
      bridgeTried = false;
    }
    if (!unreachable && !bridgeTried) {
      try {
        window.sessionStorage.setItem("pulse.bridge_tried", "1");
      } catch {
        // ignore
      }
      window.location.assign("/__pulse_session");
      return (
        <div className="flex h-dvh items-center justify-center bg-bg">
          <div className="flex items-center gap-2 text-[13.5px] text-ink-secondary">
            <span className="inline-block size-5 animate-spin rounded-full border-2 border-line-strong border-t-brand" />
            {t("auth.checking")}
          </div>
        </div>
      );
    }
    return (
      <div className="flex h-dvh items-center justify-center bg-bg px-6">
        <div className="w-full max-w-sm rounded-xl border border-line bg-surface p-6 text-center shadow-card">
          <div className="mx-auto mb-4 flex size-10 items-center justify-center rounded-xl bg-gradient-to-b from-[#3e80ee] to-[#2e69de]">
            <svg viewBox="0 0 64 64" className="size-6" fill="none" aria-hidden>
              <path d="M12 32h10l5-13 8 25 5-12h12" stroke="#fff" strokeWidth="6" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </div>
          <h1 className="text-[15px] font-semibold text-ink">
            {unreachable ? t("auth.unreachableTitle") : t("auth.unauthenticatedTitle")}
          </h1>
          <p className="mt-1.5 text-[13px] leading-relaxed text-ink-secondary">
            {unreachable
              ? t("auth.unreachableDesc", { error: reachabilityError ?? "" })
              : t("auth.unauthenticatedDesc")}
          </p>
          <div className="mt-4 flex items-center justify-center gap-2">
            {!unreachable && (
              <a
                href="/__pulse_session"
                className="inline-flex h-9 items-center rounded-md bg-brand px-4 text-[13.5px] font-medium text-white hover:bg-brand-strong"
              >
                {t("auth.ssoLogin")}
              </a>
            )}
            <button
              onClick={() => void check()}
              className="inline-flex h-9 items-center rounded-md border border-line px-4 text-[13.5px] font-medium text-ink hover:bg-bg"
            >
              {t("common.retry")}
            </button>
          </div>
        </div>
      </div>
    );
  }

  return <AuthenticatedApp />;
}

function AuthenticatedApp() {
  const qc = useQueryClient();
  const channels = useChannels();
  const start = useRealtime((s) => s.start);
  const stop = useRealtime((s) => s.stop);
  const status = useRealtime((s) => s.status);

  // Realtime: start once channels are known (subscribe filters), stop on unload.
  useEffect(() => {
    if (!channels.data) return;
    const slugs = channels.data.map((c) => c.slug);
    start(slugs);
    return () => stop();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channels.data]);

  // Events only nudge caches — REST stays authoritative. All applies are
  // invalidations, which are inherently idempotent against duplicate events.
  useEffect(() => {
    setRealtimeEventHandler((event: WsServerEvent) => {
      if (event.type.startsWith("message.")) {
        void qc.invalidateQueries({ queryKey: ["messages"] });
        void qc.invalidateQueries({ queryKey: ["message", event.aggregate.id] });
        void qc.invalidateQueries({ queryKey: queryKeys.stats });
      } else if (event.type.startsWith("source.")) {
        void qc.invalidateQueries({ queryKey: queryKeys.sources });
        void qc.invalidateQueries({ queryKey: ["messages"] });
      } else if (event.type === "device.updated") {
        void qc.invalidateQueries({ queryKey: queryKeys.devices });
      } else if (event.type === "delivery.updated") {
        void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions });
      }
    });
    setRealtimeResyncHandler(() => {
      void qc.invalidateQueries();
    });
  }, [qc]);

  // SW navigation from notification clicks.
  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.data?.type === "navigate" && typeof e.data.path === "string") {
        window.location.hash = "";
        history.pushState(null, "", e.data.path);
        window.dispatchEvent(new PopStateEvent("popstate"));
      }
    };
    navigator.serviceWorker?.addEventListener("message", onMessage);
    return () => navigator.serviceWorker?.removeEventListener("message", onMessage);
  }, []);

  // Expose connection state to the UI stores the layout already consumes.
  useEffect(() => {
    document.documentElement.dataset.realtime = status;
  }, [status]);

  return <RouterProvider router={router} />;
}
