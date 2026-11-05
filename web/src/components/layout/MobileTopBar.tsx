import { useState } from "react";
import { RotateCw, Search } from "lucide-react";
import { useQueryClient, useIsFetching } from "@tanstack/react-query";
import { cn } from "@/utils";
import { PulseLogo } from "@/components/navigation/PulseLogo";
import { ConnectionDot } from "@/components/layout/Sidebar";
import { useStats } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useT } from "@/i18n";

/** Mobile top bar: logo, unread count, live status, search entry. */
export function MobileTopBar({ onOpenSearch }: { onOpenSearch: () => void }) {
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

  return (
    <header className="sticky top-0 z-30 border-b border-line bg-surface/90 pt-safe backdrop-blur-md">
      <div className="flex h-14 items-center gap-3 px-4">
        <PulseLogo className="size-7" />
        <div className="min-w-0 flex-1">
          <div className="text-[15px] font-semibold leading-tight text-ink">Pulse</div>
          <div className="flex items-center gap-1.5 text-[11px] leading-tight text-ink-tertiary">
            <ConnectionDot status={status} />
            {unread > 0 ? t("conn.unreadCount", { n: unread }) : t("mobile.topCaughtUp")}
          </div>
        </div>
        <div className="flex items-center gap-0.5">
          <button
            type="button"
            onClick={handleRefresh}
            disabled={spinning || isFetching > 0}
            className="flex size-9 items-center justify-center rounded-full text-ink-secondary hover:bg-hover active:bg-active disabled:opacity-60"
            aria-label={t("common.refresh")}
            title={t("common.refresh")}
          >
            <RotateCw className={cn("size-[18px]", (spinning || isFetching > 0) && "animate-spin")} />
          </button>
          <button
            onClick={onOpenSearch}
            className="flex size-9 items-center justify-center rounded-full text-ink-secondary hover:bg-hover active:bg-active"
            aria-label={t("list.searchPlaceholder")}
          >
            <Search className="size-[18px]" />
          </button>
        </div>
      </div>
    </header>
  );
}
