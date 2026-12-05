import { cn } from "@/utils";
import { SlidersHorizontal, X } from "lucide-react";
import { useInbox, type InboxView } from "@/stores/inbox";
import { useStats } from "@/api/hooks";
import { useT, type TKey } from "@/i18n";

const VIEWS: Array<{ id: InboxView; labelKey: TKey }> = [
  { id: "unread", labelKey: "list.title.unread" },
  { id: "read", labelKey: "list.title.read" },
  { id: "starred", labelKey: "list.title.starred" },
  { id: "archived", labelKey: "list.title.archived" },
];

/** Compact iOS segmented inbox toolbar: view tabs, clear filters, filter entry. */
export function MobileInboxToolbar({
  filterOpen,
  onFilterOpen,
}: {
  filterOpen: boolean;
  onFilterOpen: () => void;
}) {
  const t = useT();
  const view = useInbox((s) => s.view);
  const setView = useInbox((s) => s.setView);
  const search = useInbox((s) => s.search);
  const channelFilter = useInbox((s) => s.channel);
  const priorityFilter = useInbox((s) => s.priority);
  const unread = useStats().data?.unread ?? 0;

  const filtersActive = channelFilter !== "all" || priorityFilter !== "all" || search !== "";
  const filterDotActive = channelFilter !== "all" || priorityFilter !== "all";

  return (
    <div className="flex items-center gap-2 border-b border-line/80 bg-surface/85 px-3 py-2 backdrop-blur-xl">
      <div
        className="grid min-w-0 flex-1 grid-cols-4 rounded-[10px] bg-surface-muted p-0.5"
        role="tablist"
      >
        {VIEWS.map((tab) => (
          <button
            key={tab.id}
            role="tab"
            aria-selected={view === tab.id}
            onClick={() => setView(tab.id)}
            className={cn(
              "truncate rounded-[8px] px-1.5 py-1.5 text-sm font-medium transition-all duration-150",
              view === tab.id
                ? "bg-surface font-semibold text-ink shadow-card"
                : "text-ink-secondary hover:text-ink",
            )}
          >
            {t(tab.labelKey)}
            {tab.id === "unread" && unread > 0 ? (
              <span className="ml-1 tabular-nums text-xs text-ink-tertiary">
                {unread > 99 ? "99+" : unread}
              </span>
            ) : null}
          </button>
        ))}
      </div>

      {filtersActive ? (
        <button
          onClick={() => {
            useInbox.getState().clearFilters();
            useInbox.getState().setSearch("");
          }}
          className="flex h-8 shrink-0 items-center gap-1 rounded-lg bg-brand-soft px-2 text-xs font-medium text-brand"
          aria-label={t("filter.clear")}
        >
          <X className="size-3.5" />
          {t("mobile.clear")}
        </button>
      ) : null}

      <button
        onClick={onFilterOpen}
        className={cn(
          "relative flex size-8 shrink-0 items-center justify-center rounded-lg transition-colors",
          filterOpen || filterDotActive
            ? "bg-brand-soft text-brand"
            : "bg-surface-muted text-ink-secondary hover:text-ink",
        )}
        aria-label={t("mobile.filterAria")}
        aria-expanded={filterOpen}
      >
        <SlidersHorizontal className="size-4" />
        {filterDotActive ? (
          <span className="absolute right-1 top-1 size-1.5 rounded-full bg-brand" />
        ) : null}
      </button>
    </div>
  );
}
