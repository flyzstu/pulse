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

export const queryClient = new QueryClient({
  defaultOptions: {
    // staleTime keeps resume-from-background from refetching every query at
    // once; the WebSocket (resume / replay / resync) keeps caches fresh.
    queries: { retry: 1, refetchOnWindowFocus: true, refetchOnReconnect: true, staleTime: 30_000 },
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
  const authMode = useSession((s) => s.authMode);
  const loginUrl = useSession((s) => s.loginUrl);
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
    // OIDC: redirect to the backend login endpoint automatically at most once
    // per tab. If the callback still yields no session, show the manual screen
    // (with an explicit SSO button) instead of looping. Logout keeps the flag
    // set, so signing out stays on the manual screen.
    let oidcTried: boolean;
    try {
      oidcTried = window.sessionStorage.getItem("pulse.oidc_tried") === "1";
    } catch {
      oidcTried = false;
    }
    if (!unreachable && authMode === "oidc" && loginUrl && !oidcTried) {
      try {
        window.sessionStorage.setItem("pulse.oidc_tried", "1");
      } catch {
        // ignore
      }
      window.location.assign(loginUrl);
      return (
        <div className="flex h-dvh items-center justify-center bg-bg">
          <div className="flex items-center gap-2 text-base text-ink-secondary">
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
          <h1 className="text-lg font-semibold text-ink">
            {unreachable ? t("auth.unreachableTitle") : t("auth.unauthenticatedTitle")}
          </h1>
          <p className="mt-1.5 text-base leading-relaxed text-ink-secondary">
            {unreachable
              ? t("auth.unreachableDesc", { error: reachabilityError ?? "" })
              : authMode === "oidc"
                ? t("auth.unauthenticatedDesc")
                : t("auth.tokenDesc")}
          </p>
          <div className="mt-4 flex items-center justify-center gap-2">
            {!unreachable && authMode === "oidc" && loginUrl && (
              <a
                href={loginUrl}
                className="inline-flex h-9 items-center rounded-md bg-brand px-4 text-base font-medium text-white hover:bg-brand-strong"
              >
                {t("auth.ssoLogin")}
              </a>
            )}
            <button
              onClick={() => void check()}
              className="inline-flex h-9 items-center rounded-md border border-line px-4 text-base font-medium text-ink hover:bg-bg"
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

  // Realtime: start once channels are known; key by sorted slugs so ordinary
  // channel refetches don't tear down and reconnect the WebSocket.
  const channelSlugsKey = channels.data
    ? channels.data
        .map((c) => c.slug)
        .sort()
        .join(",")
    : null;

  useEffect(() => {
    if (channelSlugsKey === null) return;
    const slugs = channelSlugsKey ? channelSlugsKey.split(",") : [];
    start(slugs);
    return () => stop();
  }, [channelSlugsKey, start, stop]);

  // Events only nudge caches — REST stays authoritative. All applies are
  // invalidations, which are inherently idempotent against duplicate events.
  useEffect(() => {
    setRealtimeEventHandler((event: WsServerEvent) => {
      if (event.type.startsWith("message.")) {
        void qc.invalidateQueries({ queryKey: ["messages"] });
        void qc.invalidateQueries({ queryKey: ["message", event.aggregate.id] });
        void qc.invalidateQueries({ queryKey: queryKeys.stats });
      } else if (event.type === "device.updated") {
        void qc.invalidateQueries({ queryKey: queryKeys.devices });
      } else if (event.type === "delivery.updated") {
        void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions });
        void qc.invalidateQueries({ queryKey: queryKeys.channels });
      }
    });
    setRealtimeResyncHandler(() => {
      void qc.invalidateQueries();
    });
  }, [qc]);

  // SW navigation from notification clicks.
  useEffect(() => {
    const allowedSchemes = new Set(["t3code:", "t3code-dev:", "t3code-preview:"]);
    const spaPrefixes = ["/inbox", "/overview", "/channels", "/devices", "/settings"];
    const handledIds = new Set<string>();

    const isSafeAppUrl = (raw: string): boolean => {
      const trimmed = raw.trim();
      if (!trimmed || trimmed.length > 2048 || /[\x00-\x1f\x7f]/.test(trimmed)) return false;
      try {
        const parsed = new URL(trimmed);
        return allowedSchemes.has(parsed.protocol) && Boolean(parsed.host);
      } catch {
        return false;
      }
    };

    const isSpaPath = (pathname: string): boolean =>
      pathname === "/" || spaPrefixes.some((p) => pathname === p || pathname.startsWith(`${p}/`));

    const navigateInApp = (rawPath: string) => {
      try {
        const target = new URL(rawPath, window.location.origin);
        if (target.origin !== window.location.origin) return;
        if (isSpaPath(target.pathname)) {
          history.pushState(null, "", `${target.pathname}${target.search}${target.hash}`);
          window.dispatchEvent(new PopStateEvent("popstate"));
        } else {
          window.location.assign(target.toString());
        }
      } catch {
        // ignore malformed path
      }
    };

    const rememberHandled = (id: unknown): boolean => {
      if (typeof id !== "string" || !id) return false;
      if (handledIds.has(id)) return true;
      handledIds.add(id);
      if (handledIds.size > 100) {
        const oldest = handledIds.values().next().value;
        if (oldest) handledIds.delete(oldest);
      }
      return false;
    };

    // Cold-start deep link handoff: consume one-time token from SW rather than
    // accepting raw ?open= URLs from arbitrary external links.
    const params = new URLSearchParams(window.location.search);
    const openToken = params.get("open_token");
    if (openToken) {
      params.delete("open_token");
      const qs = params.toString();
      history.replaceState(null, "", `${window.location.pathname}${qs ? `?${qs}` : ""}${window.location.hash}`);

      const consumeToken = async () => {
        const sw = navigator.serviceWorker?.controller ?? (await navigator.serviceWorker?.ready)?.active;
        if (!sw) return;
        const url = await new Promise<string | null>((resolve) => {
          const channel = new MessageChannel();
          const timer = window.setTimeout(() => resolve(null), 1500);
          channel.port1.onmessage = (ev: MessageEvent) => {
            window.clearTimeout(timer);
            resolve(typeof ev.data?.url === "string" ? ev.data.url : null);
          };
          sw.postMessage({ type: "consume-open-token", token: openToken }, [channel.port2]);
        });
        if (url && isSafeAppUrl(url)) {
          window.location.href = url;
        }
      };
      void consumeToken();
    }

    const onMessage = (e: MessageEvent) => {
      const type = e.data?.type;
      if (type !== "navigate" && type !== "open-external") return;
      e.ports?.[0]?.postMessage({ ack: true });
      if (rememberHandled(e.data?.id)) return;

      if (type === "navigate" && typeof e.data.path === "string") {
        navigateInApp(e.data.path);
      } else if (type === "open-external" && typeof e.data.url === "string") {
        if (typeof e.data.path === "string") {
          navigateInApp(e.data.path);
        }
        if (isSafeAppUrl(e.data.url)) {
          window.location.href = e.data.url;
        }
      }
    };

    const announceReady = () => {
      navigator.serviceWorker?.controller?.postMessage({ type: "client-ready" });
    };

    navigator.serviceWorker?.addEventListener("message", onMessage);
    navigator.serviceWorker?.addEventListener("controllerchange", announceReady);
    announceReady();
    return () => {
      navigator.serviceWorker?.removeEventListener("message", onMessage);
      navigator.serviceWorker?.removeEventListener("controllerchange", announceReady);
    };
  }, []);

  // Expose connection state to the UI stores the layout already consumes.
  useEffect(() => {
    document.documentElement.dataset.realtime = status;
  }, [status]);

  // Relay this tab's realtime state to the service worker: push suppression
  // (sw.ts) may only skip a notification when THIS tab is focused AND live.
  useEffect(() => {
    navigator.serviceWorker?.controller?.postMessage({
      type: "realtime",
      connected: status === "connected",
    });
  }, [status]);

  return <RouterProvider router={router} />;
}
