import { Suspense, useEffect, useRef, useState } from "react";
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
  const [scrolled, setScrolled] = useState(false);
  const mainRef = useRef<HTMLElement>(null);
  const location = useLocation();
  const onInbox = location.pathname.startsWith("/inbox");
  const routeKey = "/" + (location.pathname.split("/")[1] || "inbox");
  const isMobileDetail = mode === "mobile" && /^\/inbox\/[^/]+/.test(location.pathname);
  const stats = useStats();
  const unread = stats.data?.unread ?? 0;

  useEffect(() => {
    document.title = unread > 0 ? `Pulse (${unread})` : "Pulse";
  }, [unread]);

  // Mobile scroll-under: capture scrolls from <main> and any inner list scroller,
  // including the inbox list whose <main> itself does not scroll.
  useEffect(() => {
    const el = mainRef.current;
    if (!el || mode !== "mobile") {
      setScrolled(false);
      return;
    }
    setScrolled(false);
    const handleScroll = (event: Event) => {
      const target = event.target;
      if (!(target instanceof Element)) return;
      if (target.scrollHeight <= target.clientHeight) return;
      setScrolled(target.scrollTop > 4);
    };
    el.addEventListener("scroll", handleScroll, true);
    return () => el.removeEventListener("scroll", handleScroll, true);
  }, [mode, location.pathname]);

  return (
    <div className="flex h-dvh overflow-hidden bg-surface text-on-surface">
      {mode !== "mobile" && <Sidebar collapsed={collapsed} canToggle={mode === "desktop"} />}

      <div className="flex min-w-0 flex-1 flex-col">
        {mode === "mobile" && !isMobileDetail && (
          <MobileTopBar
            pathname={location.pathname}
            scrolled={scrolled}
            onOpenSearch={onInbox ? () => setSearchOpen(true) : undefined}
          />
        )}

        <main
          ref={mainRef}
          className={cn(
            "min-h-0 flex-1",
            isMobileDetail
              ? "overflow-hidden pb-0"
              : cn(
                  "pb-[calc(60px+env(safe-area-inset-bottom))] md:pb-0",
                  onInbox ? "overflow-hidden" : "overflow-y-auto overflow-x-hidden overscroll-contain",
                ),
          )}
        >
          <Suspense
            fallback={
              <div className="flex h-full items-center justify-center">
                <Spinner className="size-6 text-on-surface-variant" />
              </div>
            }
          >
            <div key={routeKey} className="h-full animate-page-enter motion-reduce:animate-none">
              <Outlet context={{ searchOpen, setSearchOpen }} />
            </div>
          </Suspense>
        </main>
      </div>

      {mode === "mobile" && !isMobileDetail && <MobileTabBar />}
    </div>
  );
}
