import { useState } from "react";
import { RotateCw, Search } from "lucide-react";
import { useQueryClient, useIsFetching } from "@tanstack/react-query";
import { cn } from "@/utils";
import { ConnectionDot } from "@/components/layout/Sidebar";
import { useStats } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useT } from "@/i18n";

/** Context-aware iOS translucent top bar for mobile (<768px). */
export function MobileTopBar({
  pathname,
  onOpenSearch,
}: {
  pathname: string;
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
    <header className="sticky top-0 z-30 border-b border-line/80 bg-surface/85 pt-safe backdrop-blur-xl">
      <div className="flex h-13 items-center gap-2.5 px-4">
        <div className="flex min-w-0 flex-1 items-baseline gap-2">
          <h1 className="truncate text-[22px] font-bold tracking-tight text-ink">{title}</h1>
          {showInboxMeta && (
            <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-secondary">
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
            className="flex size-10 items-center justify-center rounded-full text-ink-secondary hover:bg-hover active:bg-active disabled:opacity-60"
            aria-label={t("common.refresh")}
            title={t("common.refresh")}
          >
            <RotateCw className={cn("size-[18px]", (spinning || isFetching > 0) && "animate-spin")} />
          </button>
          {onOpenSearch ? (
            <button
              type="button"
              onClick={onOpenSearch}
              className="flex size-10 items-center justify-center rounded-full text-brand hover:bg-hover active:bg-active"
              aria-label={t("list.searchPlaceholder")}
            >
              <Search className="size-[18px]" />
            </button>
          ) : null}
        </div>
      </div>
    </header>
  );
}
