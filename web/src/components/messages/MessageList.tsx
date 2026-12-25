import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Archive, BellOff, CheckCheck, Inbox, RotateCw, Search, Star } from "lucide-react";
import { useInbox, type InboxView } from "@/stores/inbox";
import { useLocalPrefs } from "@/stores/settings";
import { useChannels, useMarkAllRead, useMessagesPage, useStats, useUpdateMessage } from "@/api/hooks";
import { useInboxParams } from "@/pages/inbox/useInboxParams";
import { MessageListItem } from "@/components/messages/MessageListItem";
import { FilterBar, SearchInput } from "@/components/messages/FilterBar";
import { Spinner, Tip } from "@/components/ui/primitives";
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
        "flex h-full min-w-0 flex-col",
        variant === "mobile" ? "bg-surface" : "bg-surface-low",
      )}
    >
      {variant === "desktop" ? (
        <div className="flex items-center gap-1.5 px-3 pb-1 pt-3">
          <SearchInput />
          {unreadCount > 0 && (
            <Tip content={t("list.markAllRead")}>
              <button
                type="button"
                onClick={handleMarkAllRead}
                disabled={markAllRead.isPending}
                className="md-state-layer flex size-10 shrink-0 items-center justify-center rounded-full text-on-surface-variant disabled:pointer-events-none disabled:opacity-38"
                aria-label={t("list.markAllRead")}
              >
                <CheckCheck className="size-5" aria-hidden="true" />
              </button>
            </Tip>
          )}
          <Tip content={t("common.refresh")}>
            <button
              type="button"
              onClick={() => void query.refetch()}
              disabled={query.isFetching}
              className="md-state-layer flex size-10 shrink-0 items-center justify-center rounded-full text-on-surface-variant disabled:pointer-events-none disabled:opacity-38"
              aria-label={t("common.refresh")}
            >
              <RotateCw className={cn("size-5", query.isFetching && "animate-spin")} aria-hidden="true" />
            </button>
          </Tip>
        </div>
      ) : null}

      {variant === "desktop" && (
        <div
          className="flex items-center gap-0.5 overflow-x-auto border-b border-outline-variant/60 px-2"
          role="tablist"
          aria-label={t(titleKey)}
        >
          {VIEW_TABS.map((tab) => {
            const active = view === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setView(tab.id)}
                className={cn(
                  "md-state-layer relative flex shrink-0 items-center gap-1.5 rounded-t-lg px-3.5 pb-3 pt-2.5 text-title-sm transition-colors duration-150",
                  active ? "font-semibold text-primary" : "text-on-surface-variant",
                )}
              >
                {t(tab.labelKey)}
                {tab.id === "unread" && unreadCount > 0 ? (
                  <span
                    className={cn(
                      "rounded-full px-1.5 text-label-sm tabular-nums",
                      active
                        ? "bg-primary-container text-on-primary-container"
                        : "bg-surface-highest text-on-surface-variant",
                    )}
                  >
                    {unreadCount > 99 ? "99+" : unreadCount}
                  </span>
                ) : null}
                {active && (
                  <span className="absolute inset-x-2 bottom-0 h-[3px] rounded-t-[3px] bg-primary" aria-hidden="true" />
                )}
              </button>
            );
          })}
        </div>
      )}

      {variant === "desktop" && <FilterBar onClear={() => { clearFilters(); setSearch(""); }} />}

      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-contain" role="listbox" aria-label={t(titleKey)}>
        {query.isLoading ? (
          <ListSkeleton variant={variant} />
        ) : query.isError ? (
          <ErrorState onRetry={() => void query.refetch()} />
        ) : items.length === 0 ? (
          <EmptyList view={view} filtered={hasActiveFilters()} />
        ) : (
          <>
            <ul className={cn(variant === "desktop" ? "space-y-0.5 py-1" : "bg-surface")}>
              {items.map((m) => (
                <MessageListItem
                  key={m.id}
                  message={m}
                  channelName={channelNameMap.get(m.channel) ?? m.channel}
                  selected={m.id === selectedId}
                  showReadState={view !== "archived"}
                  onSelect={onSelect}
                  density={density}
                  variant={variant}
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
              <p className="py-3 text-center text-xs text-on-surface-variant">{t("list.endReached")}</p>
            )}
          </>
        )}
      </div>

      {variant === "desktop" && (
        <footer className="border-t border-outline-variant/60 px-4 py-1.5">
          <span className="text-xs text-on-surface-variant">{t("list.loadedCount", { n: totalLoaded })}</span>
        </footer>
      )}
    </div>
  );

  function hasActiveFilters(): boolean {
    const s = useInbox.getState();
    return s.channel !== "all" || s.priority !== "all" || s.search.trim() !== "";
  }
}

function ListSkeleton({ variant }: { variant: "desktop" | "mobile" }) {
  return (
    <ul aria-hidden>
      {Array.from({ length: 8 }).map((_, i) => (
        <li
          key={i}
          className={cn(
            "flex items-start gap-3 px-4 py-3",
            variant === "desktop" && "mx-2 rounded-2xl bg-surface-low px-3",
          )}
        >
          <span className="size-9 shrink-0 rounded-full bg-surface-highest" />
          <span className="min-w-0 flex-1 space-y-1.5">
            <span className="block h-3.5 w-3/4 rounded-full bg-surface-highest" />
            <span className="block h-3 w-full rounded-full bg-surface-highest/70" />
            <span className="block h-2.5 w-1/3 rounded-full bg-surface-highest/60" />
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
        <Button variant="outlined" size="sm" onClick={onRetry}>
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
