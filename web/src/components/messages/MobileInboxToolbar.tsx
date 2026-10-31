import { cn } from "@/utils";
import { SlidersHorizontal, X } from "lucide-react";
import { useInbox, type InboxView } from "@/stores/inbox";
import { useT, type TKey } from "@/i18n";

const VIEWS: Array<{ id: InboxView; labelKey: TKey }> = [
  { id: "unread", labelKey: "list.title.unread" },
  { id: "read", labelKey: "list.title.read" },
  { id: "starred", labelKey: "list.title.starred" },
  { id: "archived", labelKey: "list.title.archived" },
];

/** Mobile inbox toolbar: view tabs, clear filters, filter entry. */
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
  const sourceFilter = useInbox((s) => s.sourceId);

  const filtersActive =
    channelFilter !== "all" || priorityFilter !== "all" || sourceFilter !== "all" || search !== "";

  return (
    <div className="flex items-center gap-1 border-b border-line bg-surface px-2 py-1.5">
      <div className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto" role="tablist">
        {VIEWS.map((tab) => (
          <button
            key={tab.id}
            role="tab"
            aria-selected={view === tab.id}
            onClick={() => setView(tab.id)}
            className={cn(
              "shrink-0 rounded-full px-3 py-1.5 text-[13px] font-medium transition-colors duration-150",
              view === tab.id ? "bg-active text-ink" : "text-ink-secondary hover:bg-hover hover:text-ink",
            )}
          >
            {t(tab.labelKey)}
          </button>
        ))}
      </div>

      {filtersActive ? (
        <button
          onClick={() => {
            useInbox.getState().clearFilters();
            useInbox.getState().setSearch("");
          }}
          className="flex h-8 shrink-0 items-center gap-1 rounded-full px-2 text-[12px] font-medium text-brand"
          aria-label={t("filter.clear")}
        >
          <X className="size-3.5" />
          {t("mobile.clear")}
        </button>
      ) : null}

      <button
        onClick={onFilterOpen}
        className={cn(
          "relative flex size-8 shrink-0 items-center justify-center rounded-full hover:bg-hover active:bg-active",
          filterOpen || channelFilter !== "all" || priorityFilter !== "all" || sourceFilter !== "all"
            ? "text-brand"
            : "text-ink-secondary",
        )}
        aria-label={t("mobile.filterAria")}
        aria-expanded={filterOpen}
      >
        <SlidersHorizontal className="size-4" />
        {channelFilter !== "all" || priorityFilter !== "all" || sourceFilter !== "all" ? (
          <span className="absolute right-1 top-1 size-1.5 rounded-full bg-brand" />
        ) : null}
      </button>
    </div>
  );
}
