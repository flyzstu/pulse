import { Search } from "lucide-react";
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
        <button
          onClick={onOpenSearch}
          className="flex size-9 items-center justify-center rounded-full text-ink-secondary hover:bg-hover active:bg-active"
          aria-label={t("list.searchPlaceholder")}
        >
          <Search className="size-[18px]" />
        </button>
      </div>
    </header>
  );
}
