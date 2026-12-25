import { Component, lazy, Suspense, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useNavigate, useParams, useOutletContext, useLocation } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { useViewportMode } from "@/hooks/useViewportMode";
import { useDebouncedValue } from "@/hooks/useDebouncedValue";
import { useChannels, useMessagesPage, useMessage, queryKeys } from "@/api/hooks";
import { useInbox, isInboxView, SIDEBAR_VIEWS, type InboxView } from "@/stores/inbox";
import { useInboxParams } from "@/pages/inbox/useInboxParams";
import { MessageList } from "@/components/messages/MessageList";
import { MobileInboxToolbar } from "@/components/messages/MobileInboxToolbar";
import { SearchInput } from "@/components/messages/FilterBar";
import { Modal, Spinner } from "@/components/ui/primitives";
import { Select, Label } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { cn } from "@/utils";
import { useT } from "@/i18n";
import type { Message, MessageListParams } from "@/api/types";

interface OutletCtx {
  searchOpen: boolean;
  setSearchOpen: (v: boolean) => void;
}

export function InboxPage() {
  const mode = useViewportMode();
  const { messageId } = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const { searchOpen, setSearchOpen } = useOutletContext<OutletCtx>();
  const selectedId = useInbox((s) => s.selectedId);
  const select = useInbox((s) => s.select);
  const view = useInbox((s) => s.view);
  const setView = useInbox((s) => s.setView);
  const [filterSheet, setFilterSheet] = useState(false);
  const [explicitOpenId, setExplicitOpenId] = useState<string | null>(messageId ?? null);
  const qc = useQueryClient();
  const inboxParams = useInboxParams();

  // Sync ?view= query param → store (sidebar links land with ?view=starred etc.).
  const urlView = new URLSearchParams(location.search).get("view");
  const urlViewValid = urlView != null && isInboxView(urlView);
  useEffect(() => {
    if (urlViewValid && urlView !== view) {
      setView(urlView as InboxView);
    }
  }, [urlViewValid, urlView, view, setView]);

  // Store → URL (view changed via tabs/toolbar inside the inbox).
  useEffect(() => {
    const params = new URLSearchParams(location.search);
    const current = params.get("view");
    // On desktop, switching tabs clears any stale /inbox/:id route param so
    // the new view's list controls the detail pane cleanly.
    const nextPath = mode === "desktop" && messageId ? "/inbox" : location.pathname;
    if (SIDEBAR_VIEWS.includes(view)) {
      if (current !== view || nextPath !== location.pathname) {
        params.set("view", view);
        navigate({ pathname: nextPath, search: `?${params.toString()}` }, { replace: true });
      }
    } else if ((current != null && isInboxView(current)) || nextPath !== location.pathname) {
      params.delete("view");
      const qs = params.toString();
      navigate({ pathname: nextPath, search: qs ? `?${qs}` : "" }, { replace: true });
    }
    // Only re-run when view changes — location updates from this same effect
    // must not retrigger it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view]);

  const handleSelect = useCallback(
    (id: string) => {
      const clicked = readCachedMessages(qc, inboxParams).find((m) => m.id === id);
      if (clicked) {
        qc.setQueryData<Message>(queryKeys.message(id), clicked);
      }
      setExplicitOpenId(id);
      select(id);
      if (mode === "mobile") navigate(`/inbox/${id}`);
      else if (messageId && messageId !== id) navigate(`/inbox/${id}`, { replace: true });
    },
    [qc, inboxParams, select, mode, navigate, messageId],
  );

  const handleBack = () => {
    if (location.pathname !== "/inbox") navigate("/inbox");
  };

  const prevMessageIdRef = useRef<string | undefined>(messageId);
  const returningFromDetail = !messageId && Boolean(prevMessageIdRef.current);
  useEffect(() => {
    prevMessageIdRef.current = messageId;
  }, [messageId]);

  if (mode === "mobile") {
    return (
      <div className="flex h-full flex-col overflow-hidden">
        {messageId ? (
          <div key={messageId} className="min-h-0 flex-1 animate-page-push motion-reduce:animate-none">
            <DetailRouteLoader id={messageId} onBack={handleBack} />
          </div>
        ) : (
          <div
            className={cn(
              "flex min-h-0 flex-1 flex-col",
              returningFromDetail && "animate-page-pop motion-reduce:animate-none",
            )}
          >
            <MobileInboxToolbar filterOpen={filterSheet} onFilterOpen={() => setFilterSheet(true)} />
            <div className="min-h-0 flex-1">
              <MessageList variant="mobile" selectedId={selectedId} onSelect={handleSelect} />
            </div>
          </div>
        )}
        <FilterSheet open={filterSheet} onClose={() => setFilterSheet(false)} />
        <MobileSearchOverlay open={searchOpen} onClose={() => setSearchOpen(false)} />
      </div>
    );
  }

  return (
    <DesktopInbox
      messageId={messageId}
      selectedId={selectedId}
      explicitOpenId={explicitOpenId}
      select={select}
      onSelect={handleSelect}
    />
  );
}

/* --------------------------------- desktop -------------------------------- */

// Detail chunk (react-markdown et al.) loads on first open, not at app boot.
const MessageDetail = lazy(() =>
  import("@/components/messages/MessageDetail").then((m) => ({ default: m.MessageDetail })),
);

/** Keeps a failed detail chunk from tearing down the whole route tree. */
class DetailErrorBoundary extends Component<
  { children: ReactNode; fallback: ReactNode },
  { error: boolean }
> {
  state = { error: false };
  static getDerivedStateFromError() {
    return { error: true };
  }
  render() {
    return this.state.error ? this.props.fallback : this.props.children;
  }
}

/** Suspense wrapper so the detail chunk never blocks the list. */
function Detail(props: { message?: Message; onBack?: () => void; showBack?: boolean; autoMarkRead?: boolean }) {
  const t = useT();
  return (
    <DetailErrorBoundary
      key={props.message?.id ?? "empty"}
      fallback={
        <div className="flex h-full flex-col items-center justify-center gap-2 px-6 text-center">
          <p className="text-body-lg font-medium text-on-surface">{t("error.loadFailed")}</p>
          <Button variant="outlined" size="sm" onClick={() => window.location.reload()}>
            {t("common.retry")}
          </Button>
        </div>
      }
    >
      <Suspense
        fallback={
          <div className="flex h-full items-center justify-center text-on-surface-variant">
            <Spinner />
          </div>
        }
      >
        <MessageDetail {...props} />
      </Suspense>
    </DetailErrorBoundary>
  );
}

function DesktopInbox({
  messageId,
  selectedId,
  explicitOpenId,
  select,
  onSelect,
}: {
  messageId: string | undefined;
  selectedId: string | null;
  explicitOpenId: string | null;
  select: (id: string | null) => void;
  onSelect: (id: string) => void;
}) {
  const t = useT();
  const qc = useQueryClient();
  const params = useInboxParams();
  // Same query key as MessageList → shared cache, no duplicate request.
  const listQuery = useMessagesPage(params);
  const cached = readCachedMessages(qc, params);

  // Route param wins; desktop always keeps a message open so the detail pane
  // is never empty. Re-runs when the first page arrives.
  useEffect(() => {
    if (messageId) {
      if (messageId !== selectedId) select(messageId);
    } else if (!selectedId && !listQuery.isLoading && cached.length > 0) {
      select(cached[0].id);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [messageId, selectedId, listQuery.isSuccess, cached.length > 0]);

  const selectedIdResolved = messageId ?? selectedId;
  const selected =
    cached.find((m) => m.id === selectedIdResolved) ??
    (selectedIdResolved ? qc.getQueryData<Message>(queryKeys.message(selectedIdResolved)) : undefined);
  const allowAutoMarkRead =
    selectedIdResolved != null && (selectedIdResolved === explicitOpenId || selectedIdResolved === messageId);

  return (
    <div className="flex h-full min-h-0">
      <div className="w-full shrink-0 md:w-[380px] xl:w-[420px]">
        <MessageList variant="desktop" selectedId={selectedIdResolved} onSelect={onSelect} />
      </div>
      <div className="min-w-0 flex-1 md:m-2 md:ml-0 md:flex md:flex-col md:overflow-hidden md:rounded-2xl md:bg-surface-lowest md:shadow-elev-1">
        {selected ? (
          <Detail message={selected} autoMarkRead={allowAutoMarkRead} />
        ) : selectedIdResolved ? (
          <DetailFallback id={selectedIdResolved} />
        ) : (
          <div className="flex h-full items-center justify-center px-6 text-center text-body-md text-on-surface-variant">
            {t("pane.selectHint")}
          </div>
        )}
      </div>
    </div>
  );
}

function readCachedMessages(qc: ReturnType<typeof useQueryClient>, params: MessageListParams): Message[] {
  const infinite = qc.getQueryData<{ pages: { data: Message[] }[] }>(["messages", params]);
  return infinite?.pages.flatMap((p) => p.data) ?? [];
}

/** Detail fetched by id (notification click-through, not in the list cache). */
function DetailFallback({ id }: { id: string }) {
  const t = useT();
  const query = useMessage(id);
  if (query.isLoading) {
    return (
      <div className="flex h-full items-center justify-center text-on-surface-variant">
        <Spinner />
      </div>
    );
  }
  if (query.isError || !query.data) {
    return (
      <div className="flex h-full flex-col items-center justify-center px-6 text-center">
        <p className="text-body-lg font-medium text-on-surface">{t("detail.notFound")}</p>
        <p className="mt-1 max-w-64 text-body-md text-on-surface-variant">{t("detail.notFoundDesc")}</p>
      </div>
    );
  }
  return <Detail message={query.data} />;
}

/* ---------------------------- mobile detail route --------------------------- */

function DetailRouteLoader({ id, onBack }: { id: string; onBack: () => void }) {
  const t = useT();
  const qc = useQueryClient();
  const params = useInboxParams();
  const cached =
    readCachedMessages(qc, params).find((m) => m.id === id) ??
    qc.getQueryData<Message>(queryKeys.message(id));
  const query = useMessage(cached ? null : id);

  if (cached) return <Detail message={cached} showBack onBack={onBack} />;

  if (query.isLoading) {
    return (
      <div className="flex h-full items-center justify-center text-on-surface-variant">
        <Spinner />
      </div>
    );
  }
  if (query.isError || !query.data) {
    return (
      <div className="flex h-full flex-col items-center justify-center px-6 text-center">
        <p className="text-body-lg font-medium text-on-surface">{t("detail.notFound")}</p>
        <p className="mt-1 max-w-64 text-body-md text-on-surface-variant">{t("detail.notFoundDesc")}</p>
        <Button variant="outlined" className="mt-4" onClick={onBack}>
          {t("detail.backToInbox")}
        </Button>
      </div>
    );
  }
  return <Detail message={query.data} showBack onBack={onBack} />;
}

/* ------------------------- mobile filter bottom sheet ------------------------ */

function FilterSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const t = useT();
  const channel = useInbox((s) => s.channel);
  const priority = useInbox((s) => s.priority);
  const setFilters = useInbox((s) => s.setFilters);
  const channels = useChannels().data ?? [];

  return (
    <Modal open={open} onOpenChange={(v) => (v ? undefined : onClose())} title={t("filters.title")} sheet>
      <div className="space-y-4">
        <div>
          <Label>{t("filters.channel")}</Label>
          <Select value={channel} onChange={(e) => setFilters({ channel: e.target.value })} aria-label={t("filter.byChannel")}>
            <option value="all">{t("filter.allChannels")}</option>
            {channels.map((c) => (
              <option key={c.id} value={c.slug}>
                {c.name}
              </option>
            ))}
          </Select>
        </div>
        <div>
          <Label>{t("filters.priority")}</Label>
          <Select value={priority} onChange={(e) => setFilters({ priority: e.target.value })} aria-label={t("filter.byPriority")}>
            <option value="all">{t("filter.allPriorities")}</option>
            <option value="critical">{t("priority.critical")}</option>
            <option value="high">{t("priority.high")}</option>
            <option value="normal">{t("priority.normal")}</option>
            <option value="low">{t("priority.low")}</option>
          </Select>
        </div>
        <div className="flex justify-between pt-1">
          <Button
            variant="text"
            onClick={() => {
              setFilters({ channel: "all", priority: "all" });
              onClose();
            }}
          >
            {t("common.reset")}
          </Button>
          <Button variant="filled" onClick={onClose}>
            {t("filters.showResults")}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

/* ----------------------------- mobile search overlay ------------------------- */

function MobileSearchOverlay({ open, onClose }: { open: boolean; onClose: () => void }) {
  const t = useT();
  const navigate = useNavigate();
  const select = useInbox((s) => s.select);
  const setSearch = useInbox((s) => s.setSearch);
  const search = useInbox((s) => s.search);
  const baseParams = useInboxParams();

  const debouncedQuery = useDebouncedValue(search, 250).trim();

  // Only fire live search when the overlay is open and the user typed a query.
  const { data, isFetching } = useMessagesPage(
    {
      ...baseParams,
      q: debouncedQuery || undefined,
      limit: 20,
    },
    { enabled: open && debouncedQuery.length > 0 },
  );
  const results = debouncedQuery ? data?.pages.flatMap((p) => p.data) ?? [] : [];

  return (
    <div
      className={`fixed inset-0 z-40 bg-surface transition-opacity duration-150 ${open ? "opacity-100" : "pointer-events-none opacity-0"}`}
      role="dialog"
      aria-label={t("list.searchPlaceholder")}
      aria-hidden={!open}
    >
      <div className="pt-safe">
        <div className="flex items-center gap-2 px-3 pt-2">
          <div className="min-w-0 flex-1">
            <SearchInput autoFocus={open} />
          </div>
          <button
            type="button"
            onClick={() => {
              setSearch("");
              onClose();
            }}
            className="md-state-layer min-h-11 shrink-0 rounded-full px-3 text-label-lg text-primary"
          >
            {t("common.cancel")}
          </button>
        </div>
        <div className="mt-1 min-h-0 overflow-y-auto pb-[calc(70px+env(safe-area-inset-bottom))]">
          {!search.trim() ? (
            <p className="px-6 pt-12 text-center text-body-md text-on-surface-variant">{t("mobile.searchHint")}</p>
          ) : !isFetching && results.length === 0 ? (
            <p className="px-6 pt-12 text-center text-body-md text-on-surface-variant">
              {t("mobile.noMatches", { q: search.trim() })}
            </p>
          ) : (
            <ul>
              {results.map((m) => (
                <li key={m.id}>
                  <button
                    type="button"
                    className="md-state-layer flex w-full items-start gap-2.5 border-b border-outline-variant/50 px-4 py-3 text-left"
                    onClick={() => {
                      select(m.id);
                      navigate(`/inbox/${m.id}`);
                      onClose();
                    }}
                  >
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-title-sm text-on-surface">{m.title}</span>
                      <span className="mt-0.5 block truncate text-body-md text-on-surface-variant">{m.source.name}</span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}
