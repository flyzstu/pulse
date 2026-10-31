import { useEffect, useState } from "react";
import { useNavigate, useParams, useOutletContext, useLocation } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { useViewportMode } from "@/hooks/useViewportMode";
import { useChannels, useMessagesPage, useMessage, useSources } from "@/api/hooks";
import { useInbox } from "@/stores/inbox";
import { useInboxParams } from "@/pages/inbox/useInboxParams";
import { MessageList } from "@/components/messages/MessageList";
import { MessageDetail } from "@/components/messages/MessageDetail";
import { MobileInboxToolbar } from "@/components/messages/MobileInboxToolbar";
import { SearchInput } from "@/components/messages/FilterBar";
import { Modal, Spinner } from "@/components/ui/primitives";
import { Select, Label } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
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
  const [filterSheet, setFilterSheet] = useState(false);

  const handleSelect = (id: string) => {
    select(id);
    if (mode === "mobile") navigate(`/inbox/${id}`);
    else if (messageId && messageId !== id) navigate(`/inbox/${id}`, { replace: true });
  };

  const handleBack = () => {
    if (location.pathname !== "/inbox") navigate("/inbox");
  };

  if (mode === "mobile") {
    return (
      <div className="flex h-full flex-col">
        {messageId ? (
          <div className="min-h-0 flex-1">
            <DetailRouteLoader id={messageId} onBack={handleBack} />
          </div>
        ) : (
          <>
            <MobileInboxToolbar filterOpen={filterSheet} onFilterOpen={() => setFilterSheet(true)} />
            <div className="min-h-0 flex-1">
              <MessageList variant="mobile" selectedId={selectedId} onSelect={handleSelect} />
            </div>
          </>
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
      select={select}
      onSelect={handleSelect}
    />
  );
}

/* --------------------------------- desktop -------------------------------- */

function DesktopInbox({
  messageId,
  selectedId,
  select,
  onSelect,
}: {
  messageId: string | undefined;
  selectedId: string | null;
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
  const selected = cached.find((m) => m.id === selectedIdResolved);

  return (
    <div className="flex h-full min-h-0">
      <div className="w-full md:w-[380px] xl:w-[420px] 2xl:w-[440px] shrink-0">
        <MessageList variant="desktop" selectedId={selectedIdResolved} onSelect={onSelect} />
      </div>
      <div className="min-w-0 flex-1">
        {selected ? (
          <MessageDetail message={selected} />
        ) : selectedIdResolved ? (
          <DetailFallback id={selectedIdResolved} />
        ) : (
          <div className="flex h-full items-center justify-center px-6 text-center text-[13px] text-ink-tertiary">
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
      <div className="flex h-full items-center justify-center text-ink-tertiary">
        <Spinner />
      </div>
    );
  }
  if (query.isError || !query.data) {
    return (
      <div className="flex h-full flex-col items-center justify-center px-6 text-center">
        <p className="text-[14px] font-medium text-ink">{t("detail.notFound")}</p>
        <p className="mt-1 max-w-64 text-[13px] text-ink-secondary">{t("detail.notFoundDesc")}</p>
      </div>
    );
  }
  return <MessageDetail message={query.data} />;
}

/* ---------------------------- mobile detail route --------------------------- */

function DetailRouteLoader({ id, onBack }: { id: string; onBack: () => void }) {
  const t = useT();
  const qc = useQueryClient();
  const params = useInboxParams();
  const cached = readCachedMessages(qc, params).find((m) => m.id === id);
  const query = useMessage(cached ? null : id);

  if (cached) return <MessageDetail message={cached} showBack onBack={onBack} />;

  if (query.isLoading) {
    return (
      <div className="flex h-full items-center justify-center text-ink-tertiary">
        <Spinner />
      </div>
    );
  }
  if (query.isError || !query.data) {
    return (
      <div className="flex h-full flex-col items-center justify-center px-6 text-center">
        <p className="text-[14px] font-medium text-ink">{t("detail.notFound")}</p>
        <p className="mt-1 max-w-64 text-[13px] text-ink-secondary">{t("detail.notFoundDesc")}</p>
        <Button variant="secondary" className="mt-4" onClick={onBack}>
          {t("detail.backToInbox")}
        </Button>
      </div>
    );
  }
  return <MessageDetail message={query.data} showBack onBack={onBack} />;
}

/* ------------------------- mobile filter bottom sheet ------------------------ */

function FilterSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const t = useT();
  const channel = useInbox((s) => s.channel);
  const priority = useInbox((s) => s.priority);
  const sourceId = useInbox((s) => s.sourceId);
  const setFilters = useInbox((s) => s.setFilters);
  const channels = useChannels().data ?? [];
  const sources = useSources().data ?? [];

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
        <div>
          <Label>{t("filters.source")}</Label>
          <Select value={sourceId} onChange={(e) => setFilters({ sourceId: e.target.value })} aria-label={t("filter.bySource")}>
            <option value="all">{t("filter.allSources")}</option>
            {sources.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </Select>
        </div>
        <div className="flex justify-between pt-1">
          <Button
            variant="ghost"
            onClick={() => {
              setFilters({ channel: "all", priority: "all", sourceId: "all" });
              onClose();
            }}
          >
            {t("common.reset")}
          </Button>
          <Button variant="primary" onClick={onClose}>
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

  // Live search runs a dedicated page query with the q term applied.
  const { data, isFetching } = useMessagesPage({
    ...baseParams,
    q: search.trim() || undefined,
    limit: 20,
  });
  const results = search.trim() ? data?.pages.flatMap((p) => p.data) ?? [] : [];

  return (
    <div
      className={`fixed inset-0 z-40 bg-bg transition-opacity duration-150 ${open ? "opacity-100" : "pointer-events-none opacity-0"}`}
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
            onClick={() => {
              setSearch("");
              onClose();
            }}
            className="h-9 shrink-0 rounded-full px-2 text-[14px] font-medium text-brand"
          >
            {t("common.cancel")}
          </button>
        </div>
        <div className="mt-1 min-h-0 overflow-y-auto pb-[calc(70px+env(safe-area-inset-bottom))]">
          {!search.trim() ? (
            <p className="px-6 pt-12 text-center text-[13px] text-ink-tertiary">{t("mobile.searchHint")}</p>
          ) : !isFetching && results.length === 0 ? (
            <p className="px-6 pt-12 text-center text-[13px] text-ink-tertiary">
              {t("mobile.noMatches", { q: search.trim() })}
            </p>
          ) : (
            <ul>
              {results.map((m) => (
                <li key={m.id}>
                  <button
                    className="flex w-full items-start gap-2.5 border-b border-line/70 px-4 py-3 text-left hover:bg-hover active:bg-active"
                    onClick={() => {
                      select(m.id);
                      navigate(`/inbox/${m.id}`);
                      onClose();
                    }}
                  >
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[13.5px] font-medium text-ink">{m.title}</span>
                      <span className="mt-0.5 block truncate text-[12px] text-ink-secondary">{m.source.name}</span>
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
