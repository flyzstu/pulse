import { useEffect, useState } from "react";
import { Outlet, useLocation } from "react-router";
import { Sidebar } from "@/components/layout/Sidebar";
import { MobileTopBar } from "@/components/layout/MobileTopBar";
import { MobileTabBar } from "@/components/layout/MobileTabBar";
import { useViewportMode } from "@/hooks/useViewportMode";
import { useUi } from "@/stores/ui";
import { useStats } from "@/api/hooks";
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
  const stats = useStats();
  const unread = stats.data?.unread ?? 0;

  useEffect(() => {
    document.title = unread > 0 ? `Pulse (${unread})` : "Pulse";
  }, [unread]);

  return (
    <div className="flex h-dvh overflow-hidden bg-bg">
      {mode !== "mobile" && <Sidebar collapsed={collapsed} />}

      <div className="flex min-w-0 flex-1 flex-col">
        {mode === "mobile" && <MobileTopBar onOpenSearch={onInbox ? () => setSearchOpen(true) : () => {}} />}

        <main
          className={cn(
            "min-h-0 flex-1 pb-[calc(62px+env(safe-area-inset-bottom))] md:pb-0",
            onInbox ? "overflow-hidden" : "overflow-y-auto overscroll-contain",
          )}
        >
          <Outlet context={{ searchOpen, setSearchOpen }} />
        </main>
      </div>

      {mode === "mobile" && <MobileTabBar />}
    </div>
  );
}
