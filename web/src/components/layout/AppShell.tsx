import { useEffect, useRef, useState } from "react";
import { Outlet, useLocation } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { Sidebar } from "@/components/layout/Sidebar";
import { MobileTopBar } from "@/components/layout/MobileTopBar";
import { MobileTabBar } from "@/components/layout/MobileTabBar";
import { useViewportMode } from "@/hooks/useViewportMode";
import { usePullToRefresh } from "@/hooks/usePullToRefresh";
import { useUi } from "@/stores/ui";
import { useStats } from "@/api/hooks";

/**
 * Responsive application frame.
 *   mobile   — top bar + page + bottom tab bar
 *   tablet   — icon-collapsed sidebar + page
 *   desktop  — full sidebar + page
 */
export function AppShell() {
  const mode = useViewportMode();
  const collapsedPref = useUi((s) => s.sidebarCollapsed);
  const collapsed = mode === "tablet" ? true : collapsedPref;
  const [searchOpen, setSearchOpen] = useState(false);
  const location = useLocation();
  const onInbox = location.pathname.startsWith("/inbox");
  const stats = useStats();
  const unread = stats.data?.unread ?? 0;
  const mainRef = useRef<HTMLElement>(null);
  const qc = useQueryClient();
  // Pull-to-refresh (mobile gesture): invalidate everything once — REST stays
  // authoritative and every visible query refetches, same semantics as a WS
  // event batch. Desktop never mounts touch listeners, so this is inert there.
  const { pullPx, refreshing } = usePullToRefresh(
    mainRef,
    () => qc.invalidateQueries(),
    64,
  );

  useEffect(() => {
    document.title = unread > 0 ? `Pulse (${unread})` : "Pulse";
  }, [unread]);

  return (
    <div className="flex h-dvh overflow-hidden bg-bg">
      {mode !== "mobile" && <Sidebar collapsed={collapsed} />}

      <div className="flex min-w-0 flex-1 flex-col">
        {mode === "mobile" && <MobileTopBar onOpenSearch={onInbox ? () => setSearchOpen(true) : () => {}} />}

        <main
          ref={mainRef}
          className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-[calc(62px+env(safe-area-inset-bottom))] md:pb-0"
        >
          {(pullPx > 0 || refreshing) && (
            <div
              className="flex items-end justify-center overflow-hidden"
              style={{ height: pullPx, transition: pullPx === 0 || refreshing ? "height 150ms ease-out" : "none" }}
            >
              <span
                className={`mb-2 inline-block size-5 rounded-full border-2 border-line-strong border-t-brand ${
                  refreshing ? "animate-spin" : ""
                }`}
                style={{ transform: refreshing ? undefined : `rotate(${pullPx * 3}deg)` }}
              />
            </div>
          )}
          <Outlet context={{ searchOpen, setSearchOpen }} />
        </main>
      </div>

      {mode === "mobile" && <MobileTabBar />}
    </div>
  );
}
