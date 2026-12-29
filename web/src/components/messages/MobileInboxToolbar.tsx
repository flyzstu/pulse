import { cn } from "@/utils";
import { CheckCheck, SlidersHorizontal, X } from "lucide-react";
import { useInbox, type InboxView } from "@/stores/inbox";
import { useMarkAllRead, useStats, useTags } from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { Chip } from "@/components/ui/badge";
import { useT, type TKey } from "@/i18n";

const VIEWS: Array<{ id: InboxView; labelKey: TKey }> = [
  { id: "unread", labelKey: "list.title.unread" },
  { id: "read", labelKey: "list.title.read" },
  { id: "starred", labelKey: "list.title.starred" },
  { id: "archived", labelKey: "list.title.archived" },
];

/** MD3 inbox toolbar: primary tabs + scrollable filter chip row. */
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
  const tagFilter = useInbox((s) => s.tag);
  const setFilters = useInbox((s) => s.setFilters);
  const tags = useTags(channelFilter !== "all" ? channelFilter : undefined).data ?? [];
  const unread = useStats().data?.unread ?? 0;
  const markAllRead = useMarkAllRead();

  const filtersActive = channelFilter !== "all" || priorityFilter !== "all" || tagFilter !== "all" || search !== "";
  const filterDotActive = channelFilter !== "all" || priorityFilter !== "all";

  const handleMarkAllRead = () => {
    const input =
      channelFilter !== "all" || priorityFilter !== "all" || tagFilter !== "all"
        ? {
            channel: channelFilter !== "all" ? channelFilter : undefined,
            priority: priorityFilter !== "all" ? priorityFilter : undefined,
            tag: tagFilter !== "all" ? tagFilter : undefined,
          }
        : undefined;
    markAllRead.mutate(input, {
      onSuccess: (res) => {
        if (res.updated > 0) toast(t("toast.allMarkedRead", { n: res.updated }));
        else toast(t("toast.noUnreadToClear"));
      },
      onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
    });
  };

  return (
    <div className="bg-surface">
      <div
        className="grid grid-cols-4 border-b border-outline-variant/60"
        role="tablist"
        aria-label={t("nav.inbox")}
      >
        {VIEWS.map((tab) => {
          const active = view === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setView(tab.id)}
              className={cn(
                "md-state-layer relative flex min-h-12 min-w-0 items-center justify-center gap-1 px-1 text-title-sm transition-colors",
                active ? "font-semibold text-primary" : "text-on-surface-variant",
              )}
            >
              <span className="truncate">{t(tab.labelKey)}</span>
              {tab.id === "unread" && unread > 0 ? (
                <span
                  className={cn(
                    "shrink-0 text-label-sm tabular-nums",
                    active ? "text-primary" : "text-on-surface-variant/80",
                  )}
                >
                  {unread > 99 ? "99+" : unread}
                </span>
              ) : null}
              {active && (
                <span className="absolute inset-x-2 bottom-0 h-[3px] rounded-t-[3px] bg-primary" aria-hidden="true" />
              )}
            </button>
          );
        })}
      </div>

      <div className="flex items-center gap-2 overflow-x-auto px-3 py-2 [scrollbar-width:none]">
        <Chip
          selected={filterOpen || filterDotActive}
          onClick={onFilterOpen}
          aria-expanded={filterOpen}
          leadingIcon={<SlidersHorizontal className="size-3.5" aria-hidden="true" />}
          className="min-h-11 shrink-0 px-3.5"
        >
          {t("mobile.filterAria")}
        </Chip>

        {tags.slice(0, 12).map((item) => {
          const selected = tagFilter === item.tag;
          return (
            <Chip
              key={item.tag}
              selected={selected}
              onClick={() => setFilters({ tag: selected ? "all" : item.tag })}
              className="min-h-11 shrink-0 px-3"
            >
              #{item.tag}
              {item.unread > 0 ? ` ${item.unread}` : ""}
            </Chip>
          );
        })}

        {view === "unread" && unread > 0 ? (
          <Chip
            onClick={handleMarkAllRead}
            disabled={markAllRead.isPending}
            leadingIcon={<CheckCheck className="size-3.5" aria-hidden="true" />}
            className="min-h-11 shrink-0 px-3.5 disabled:pointer-events-none disabled:opacity-38"
          >
            {t("list.markAllRead")}
          </Chip>
        ) : null}

        {filtersActive ? (
          <Chip
            onClick={() => {
              useInbox.getState().clearFilters();
              useInbox.getState().setSearch("");
            }}
            leadingIcon={<X className="size-3.5" aria-hidden="true" />}
            className="min-h-11 shrink-0 px-3.5"
          >
            {t("mobile.clear")}
          </Chip>
        ) : null}
      </div>
    </div>
  );
}
