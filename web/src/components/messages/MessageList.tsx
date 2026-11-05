import { Archive, BellOff, Inbox, RotateCw, Search, Star } from "lucide-react";
import { useInbox, type InboxView } from "@/stores/inbox";
import { useLocalPrefs } from "@/stores/settings";
import { useMessagesPage } from "@/api/hooks";
import { useInboxParams } from "@/pages/inbox/useInboxParams";
import { MessageListItem } from "@/components/messages/MessageListItem";
import { FilterBar, SearchInput } from "@/components/messages/FilterBar";
import { EmptyState } from "@/components/common/EmptyState";
import { Button } from "@/components/ui/button";
import { cn } from "@/utils";
import { useT, type TKey } from "@/i18n";

const VIEW_TABS: Array<{ id: InboxView; labelKey: TKey }> = [
  { id: "unread", labelKey: "list.title.unread" },
  { id: "read", labelKey: "list.title.read" },
  { id: "starred", labelKey: "list.title.starred" },
  { id: "archived", labelKey: "list.title.archived" },
];

interface Props {
  selectedId: string | null;
  onSelect: (id: string) => void;
  /** Mobile renders its own toolbar; desktop shows search + filters inline. */
  variant: "desktop" | "mobile";
}

export function MessageList({ selectedId, onSelect, variant }: Props) {
  const t = useT();
  const view = useInbox((s) => s.view);
  const setView = useInbox((s) => s.setView);
  const clearFilters = useInbox((s) => s.clearFilters);
  const setSearch = useInbox((s) => s.setSearch);
  const density = useLocalPrefs((s) => s.density);
  const params = useInboxParams();

  const query = useMessagesPage(params);
  const pages = query.data?.pages ?? [];
  const items = pages.flatMap((p) => p.data);
  const hasMore = query.data?.pages.at(-1)?.meta.has_more ?? false;
  const totalLoaded = items.length;

  const titleKey: TKey = `list.title.${view}` as TKey;

  return (
    <div className="flex h-full min-w-0 flex-col bg-surface md:border-r md:border-line">
      {variant === "desktop" ? (
        <div className="space-y-2 px-4 pb-2 pt-4">
          <div className="flex items-center justify-between gap-2">
            <h1 className="text-[17px] font-semibold text-ink">{t(titleKey)}</h1>
            <div className="flex items-center gap-1.5">
              <span className="text-[11px] tabular-nums text-ink-tertiary">
                {query.isFetching && !query.isFetchingNextPage ? t("list.loadingMore") : null}
              </span>
              <button
                type="button"
                onClick={() => void query.refetch()}
                disabled={query.isFetching}
                className="flex size-7 items-center justify-center rounded-md text-ink-tertiary hover:bg-hover hover:text-ink active:bg-active disabled:opacity-50"
                aria-label={t("common.refresh")}
                title={t("common.refresh")}
              >
                <RotateCw className={cn("size-3.5", query.isFetching && "animate-spin")} />
              </button>
            </div>
          </div>
          <SearchInput />
        </div>
      ) : null}

      {variant === "desktop" && (
        <div className="flex items-center gap-1 border-t border-line px-2 pt-1.5">
          <div className="flex items-center gap-0.5 overflow-x-auto" role="tablist" aria-label={t("list.title.unread")}>
            {VIEW_TABS.map((tab) => (
              <button
                key={tab.id}
                role="tab"
                aria-selected={view === tab.id}
                onClick={() => setView(tab.id)}
                className={cn(
                  "shrink-0 rounded-md px-2.5 py-1.5 text-[12.5px] font-medium transition-colors duration-150",
                  view === tab.id ? "bg-active text-ink" : "text-ink-secondary hover:bg-hover hover:text-ink",
                )}
              >
                {t(tab.labelKey)}
              </button>
            ))}
          </div>
        </div>
      )}

      {variant === "desktop" && <FilterBar onClear={() => { clearFilters(); setSearch(""); }} />}

      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain" role="listbox" aria-label={t("list.title.unread")}>
        {query.isLoading ? (
          <ListSkeleton />
        ) : query.isError ? (
          <ErrorState onRetry={() => void query.refetch()} />
        ) : items.length === 0 ? (
          <EmptyList view={view} filtered={hasActiveFilters()} />
        ) : (
          <>
            <ul>
              {items.map((m) => (
                <MessageListItem
                  key={m.id}
                  message={m}
                  selected={m.id === selectedId}
                  showReadState={view !== "archived"}
                  onSelect={onSelect}
                  density={density}
                />
              ))}
            </ul>
            {hasMore && (
              <div className="flex justify-center py-3">
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={query.isFetchingNextPage}
                  onClick={() => void query.fetchNextPage()}
                >
                  {query.isFetchingNextPage ? t("list.loadingMore") : t("list.loadMore")}
                </Button>
              </div>
            )}
            {!hasMore && totalLoaded > 0 && (
              <p className="py-3 text-center text-[11px] text-ink-tertiary">{t("list.endReached")}</p>
            )}
          </>
        )}
      </div>

      {variant === "desktop" && (
        <footer className="border-t border-line px-4 py-1.5">
          <span className="text-[11px] text-ink-tertiary">{t("list.loadedCount", { n: totalLoaded })}</span>
        </footer>
      )}
    </div>
  );

  function hasActiveFilters(): boolean {
    const s = useInbox.getState();
    return s.channel !== "all" || s.priority !== "all" || s.sourceId !== "all" || s.search.trim() !== "";
  }
}

function ListSkeleton() {
  return (
    <ul aria-hidden>
      {Array.from({ length: 8 }).map((_, i) => (
        <li key={i} className="flex items-start gap-2.5 border-b border-line/70 px-4 py-2.5">
          <span className="mt-1 size-[7px] rounded-full bg-surface-muted" />
          <span className="min-w-0 flex-1 space-y-1.5">
            <span className="block h-3.5 w-3/4 rounded bg-surface-muted" />
            <span className="block h-3 w-full rounded bg-surface-muted/70" />
            <span className="block h-2.5 w-1/3 rounded bg-surface-muted/60" />
          </span>
        </li>
      ))}
    </ul>
  );
}

function ErrorState({ onRetry }: { onRetry: () => void }) {
  const t = useT();
  return (
    <EmptyState
      icon={<Search />}
      title={t("list.loadFailed")}
      description={undefined}
      action={
        <Button variant="secondary" size="sm" onClick={onRetry}>
          {t("common.retry")}
        </Button>
      }
    />
  );
}

function EmptyList({ view, filtered }: { view: InboxView; filtered: boolean }) {
  const t = useT();
  if (filtered) {
    return <EmptyState icon={<Search />} title={t("empty.noMatches")} description={t("empty.noMatchesDesc")} />;
  }
  switch (view) {
    case "starred":
      return <EmptyState icon={<Star />} title={t("empty.starred")} description={t("empty.starredDesc")} />;
    case "archived":
      return <EmptyState icon={<Archive />} title={t("empty.archived")} description={t("empty.archivedDesc")} />;
    case "read":
      return <EmptyState icon={<Inbox />} title={t("empty.readTitle")} description={t("empty.readDesc")} />;
    default:
      return <EmptyState icon={<BellOff />} title={t("empty.unread")} description={t("empty.unreadDesc")} />;
  }
}
