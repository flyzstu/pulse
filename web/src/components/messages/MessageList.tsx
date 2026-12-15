import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Archive, BellOff, CheckCheck, Inbox, RotateCw, Search, Star } from "lucide-react";
import { useInbox, type InboxView } from "@/stores/inbox";
import { useLocalPrefs } from "@/stores/settings";
import { useChannels, useMarkAllRead, useMessagesPage, useStats, useUpdateMessage } from "@/api/hooks";
import { useInboxParams } from "@/pages/inbox/useInboxParams";
import { MessageListItem } from "@/components/messages/MessageListItem";
import { FilterBar, SearchInput } from "@/components/messages/FilterBar";
import { Spinner } from "@/components/ui/primitives";
import { EmptyState } from "@/components/common/EmptyState";
import { Button } from "@/components/ui/button";
import { toast } from "@/stores/toasts";
import { cn } from "@/utils";
import { useT, type TKey } from "@/i18n";
import type { Message } from "@/api/types";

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
  const channels = useChannels().data;
  const unreadCount = useStats().data?.unread ?? 0;
  const update = useUpdateMessage();
  const markAllRead = useMarkAllRead();
  const [swipedId, setSwipedId] = useState<string | null>(null);
  const pages = query.data?.pages ?? [];
  const items = useMemo(() => pages.flatMap((p) => p.data), [pages]);
  const hasMore = query.data?.pages.at(-1)?.meta.has_more ?? false;
  const totalLoaded = items.length;

  const channelNameMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const c of channels ?? []) map.set(c.slug, c.name);
    return map;
  }, [channels]);

  const handleQuickToggleRead = useCallback(
    (msg: Message) => {
      const nextStatus = msg.status === "unread" ? "read" : "unread";
      setSwipedId(null);
      update.mutate(
        { id: msg.id, input: { status: nextStatus } },
        {
          onSuccess: () =>
            toast(nextStatus === "read" ? t("toast.markedRead") : t("toast.markedUnread")),
          onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
        },
      );
    },
    [update, t],
  );

  const handleQuickArchive = useCallback(
    (msg: Message) => {
      setSwipedId(null);
      update.mutate(
        { id: msg.id, input: { status: "archived" } },
        {
          onSuccess: () => toast(t("toast.archived")),
          onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
        },
      );
    },
    [update, t],
  );

  const handleMarkAllRead = useCallback(() => {
    const input =
      params.channel || params.priority
        ? { channel: params.channel, priority: params.priority }
        : undefined;
    markAllRead.mutate(input, {
      onSuccess: (res) => {
        if (res.updated > 0) toast(t("toast.allMarkedRead", { n: res.updated }));
        else toast(t("toast.noUnreadToClear"));
      },
      onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
    });
  }, [markAllRead, params.channel, params.priority, t]);

  // Desktop keyboard navigation: j/k or ArrowDown/ArrowUp moves selection.
  useEffect(() => {
    if (variant !== "desktop" || items.length === 0) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable)
      ) {
        return;
      }
      if (e.key === "j" || e.key === "ArrowDown") {
        e.preventDefault();
        const idx = items.findIndex((m) => m.id === selectedId);
        const next = items[Math.min(idx + 1, items.length - 1)] ?? items[0];
        if (next) onSelect(next.id);
      } else if (e.key === "k" || e.key === "ArrowUp") {
        e.preventDefault();
        const idx = items.findIndex((m) => m.id === selectedId);
        const prev = items[Math.max(idx - 1, 0)] ?? items[0];
        if (prev) onSelect(prev.id);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [variant, items, selectedId, onSelect]);

  const titleKey: TKey = `list.title.${view}` as TKey;

  // Touch UX: auto-fetch the next page as the sentinel nears the viewport
  // (200px early) instead of requiring a manual "load more" tap.
  const loadMoreRef = useRef<HTMLDivElement | null>(null);
  const loadedRef = useRef(0);
  loadedRef.current = items.length;
  // Contract guard: a misbehaving server (has_more with an empty page) must
  // not turn the sentinel into an endless fetch loop. Reset on filter change.
  const exhaustedRef = useRef(false);
  const filterKey = `${view}|${params.channel}|${params.priority}|${params.q ?? ""}`;
  useEffect(() => {
    exhaustedRef.current = false;
  }, [filterKey]);
  useEffect(() => {
    const el = loadMoreRef.current;
    if (!el || !hasMore) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting) || exhaustedRef.current) return;
        if (query.isFetchingNextPage) return;
        const before = loadedRef.current;
        void query.fetchNextPage().then(() => {
          if (loadedRef.current === before) exhaustedRef.current = true;
        });
      },
      { rootMargin: "200px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [hasMore, query.isFetchingNextPage, query.fetchNextPage, query.isError]);

  return (
    <div
      className={cn(
        "flex h-full min-w-0 flex-col md:border-r md:border-line",
        variant === "mobile" ? "bg-bg" : "bg-surface",
      )}
    >
      {variant === "desktop" ? (
        <div className="space-y-2 px-4 pb-2 pt-4">
          <div className="flex items-center justify-between gap-2">
            <h1 className="text-xl font-semibold text-ink">{t(titleKey)}</h1>
            <div className="flex items-center gap-1">
              <span className="text-xs tabular-nums text-ink-tertiary">
                {query.isFetching && !query.isFetchingNextPage ? t("list.loadingMore") : null}
              </span>
              {unreadCount > 0 && (
                <button
                  type="button"
                  onClick={handleMarkAllRead}
                  disabled={markAllRead.isPending}
                  className="flex h-9 items-center gap-1 rounded-md px-2 text-xs font-medium text-ink-secondary hover:bg-hover hover:text-ink active:bg-active disabled:opacity-50"
                  aria-label={t("list.markAllRead")}
                  title={t("list.markAllRead")}
                >
                  <CheckCheck className="size-4" />
                  <span className="hidden xl:inline">{t("list.markAllRead")}</span>
                </button>
              )}
              <button
                type="button"
                onClick={() => void query.refetch()}
                disabled={query.isFetching}
                className="-mr-1 flex size-9 items-center justify-center rounded-md text-ink-tertiary hover:bg-hover hover:text-ink active:bg-active disabled:opacity-50"
                aria-label={t("common.refresh")}
                title={t("common.refresh")}
              >
                <RotateCw className={cn("size-4", query.isFetching && "animate-spin")} />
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
                  "shrink-0 rounded-md px-3 py-2.5 text-sm font-medium transition-colors duration-150",
                  view === tab.id ? "bg-active text-ink" : "text-ink-secondary hover:bg-hover hover:text-ink",
                )}
              >
                {t(tab.labelKey)}
                {tab.id === "unread" && unreadCount > 0 ? (
                  <span className="ml-1.5 rounded-full bg-brand-soft px-1.5 py-px text-xs tabular-nums text-brand">
                    {unreadCount > 99 ? "99+" : unreadCount}
                  </span>
                ) : null}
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
            <ul
              className={cn(
                variant === "mobile" &&
                  "mx-3 my-2.5 overflow-hidden rounded-2xl border border-line/70 bg-surface shadow-card",
              )}
            >
              {items.map((m) => (
                <MessageListItem
                  key={m.id}
                  message={m}
                  channelName={channelNameMap.get(m.channel) ?? m.channel}
                  selected={m.id === selectedId}
                  showReadState={view !== "archived"}
                  onSelect={onSelect}
                  density={density}
                  enableSwipe={variant === "mobile"}
                  swiped={swipedId === m.id}
                  onSwipeChange={setSwipedId}
                  onQuickToggleRead={handleQuickToggleRead}
                  onQuickArchive={handleQuickArchive}
                />
              ))}
            </ul>
            {hasMore && (
              <div ref={loadMoreRef} className="flex justify-center py-3">
                <Spinner className="size-5" />
              </div>
            )}
            {!hasMore && totalLoaded > 0 && (
              <p className="py-3 text-center text-xs text-ink-tertiary">{t("list.endReached")}</p>
            )}
          </>
        )}
      </div>

      {variant === "desktop" && (
        <footer className="border-t border-line px-4 py-1.5">
          <span className="text-xs text-ink-tertiary">{t("list.loadedCount", { n: totalLoaded })}</span>
        </footer>
      )}
    </div>
  );

  function hasActiveFilters(): boolean {
    const s = useInbox.getState();
    return s.channel !== "all" || s.priority !== "all" || s.search.trim() !== "";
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
