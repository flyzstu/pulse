import { useState } from "react";
import { RotateCw, Search } from "lucide-react";
import { useQueryClient, useIsFetching } from "@tanstack/react-query";
import { cn } from "@/utils";
import { ConnectionDot } from "@/components/layout/Sidebar";
import { useStats } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useT } from "@/i18n";

/** MD3 small top app bar for mobile (<768px); tonal fill on scroll-under. */
export function MobileTopBar({
  pathname,
  scrolled = false,
  onOpenSearch,
}: {
  pathname: string;
  scrolled?: boolean;
  onOpenSearch?: () => void;
}) {
  const t = useT();
  const unread = useStats().data?.unread ?? 0;
  const status = useRealtime((s) => s.status);
  const qc = useQueryClient();
  const isFetching = useIsFetching();
  const [spinning, setSpinning] = useState(false);

  const handleRefresh = async () => {
    setSpinning(true);
    try {
      await qc.invalidateQueries();
    } finally {
      setTimeout(() => setSpinning(false), 500);
    }
  };

  const title = pathname.startsWith("/channels")
    ? t("ch.title")
    : pathname.startsWith("/devices")
      ? t("nav.devices")
      : pathname.startsWith("/settings")
        ? t("nav.settings")
        : pathname.startsWith("/overview")
          ? t("ov.title")
          : t("nav.inbox");

  const showInboxMeta = pathname.startsWith("/inbox");

  return (
    <header
      className={cn(
        "sticky top-0 z-30 pt-safe transition-colors duration-200 motion-reduce:transition-none",
        scrolled ? "bg-surface-container" : "bg-surface",
      )}
    >
      <div className="flex min-h-16 items-center gap-2 px-4">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <h1 className="truncate text-title-lg font-medium text-on-surface">{title}</h1>
          {showInboxMeta && (
            <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-surface-high px-2.5 py-1 text-label-md text-on-surface-variant">
              <ConnectionDot status={status} />
              {unread > 0 ? t("conn.unreadCount", { n: unread }) : t("mobile.topCaughtUp")}
            </span>
          )}
        </div>
        <div className="flex items-center gap-0.5">
          <button
            type="button"
            onClick={handleRefresh}
            disabled={spinning || isFetching > 0}
            className="md-state-layer flex size-12 items-center justify-center rounded-full text-on-surface-variant disabled:pointer-events-none disabled:opacity-40"
            aria-label={t("common.refresh")}
            title={t("common.refresh")}
          >
            <RotateCw
              className={cn("size-5", (spinning || isFetching > 0) && "animate-spin")}
              aria-hidden="true"
            />
          </button>
          {onOpenSearch ? (
            <button
              type="button"
              onClick={onOpenSearch}
              className="md-state-layer flex size-12 items-center justify-center rounded-full text-primary"
              aria-label={t("list.searchPlaceholder")}
              title={t("list.searchPlaceholder")}
            >
              <Search className="size-5" aria-hidden="true" />
            </button>
          ) : null}
        </div>
      </div>
    </header>
  );
}
