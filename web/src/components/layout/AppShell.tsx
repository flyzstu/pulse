import { Suspense, useEffect, useState } from "react";
import { Outlet, useLocation } from "react-router";
import { Sidebar } from "@/components/layout/Sidebar";
import { MobileTopBar } from "@/components/layout/MobileTopBar";
import { MobileTabBar } from "@/components/layout/MobileTabBar";
import { useViewportMode } from "@/hooks/useViewportMode";
import { useUi } from "@/stores/ui";
import { useStats } from "@/api/hooks";
import { Spinner } from "@/components/ui/primitives";
import { cn } from "@/utils";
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
  const isMobileDetail = mode === "mobile" && /^\/inbox\/[^/]+/.test(location.pathname);
  const stats = useStats();
  const unread = stats.data?.unread ?? 0;

  useEffect(() => {
    document.title = unread > 0 ? `Pulse (${unread})` : "Pulse";
  }, [unread]);

  return (
    <div className="flex h-dvh overflow-hidden bg-bg">
      {mode !== "mobile" && <Sidebar collapsed={collapsed} />}

      <div className="flex min-w-0 flex-1 flex-col">
        {mode === "mobile" && !isMobileDetail && (
          <MobileTopBar
            pathname={location.pathname}
            onOpenSearch={onInbox ? () => setSearchOpen(true) : undefined}
          />
        )}

        <main
          className={cn(
            "min-h-0 flex-1 md:pb-0",
            isMobileDetail
              ? "overflow-hidden pb-0"
              : cn(
                  "pb-[calc(82px+env(safe-area-inset-bottom))]",
                  onInbox ? "overflow-hidden" : "overflow-y-auto overscroll-contain",
                ),
          )}
        >
          <Suspense
            fallback={
              <div className="flex h-full items-center justify-center">
                <Spinner className="size-6 text-ink-tertiary" />
              </div>
            }
          >
            <Outlet context={{ searchOpen, setSearchOpen }} />
          </Suspense>
        </main>
      </div>

      {mode === "mobile" && !isMobileDetail && <MobileTabBar />}
    </div>
  );
}
