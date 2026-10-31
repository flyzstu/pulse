import { Filter, Search, X } from "lucide-react";
import { Select } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { useInbox } from "@/stores/inbox";
import { useChannels, useSources } from "@/api/hooks";
import { useT } from "@/i18n";

/** Inline filter controls: channel / priority / source. Values are contract params. */
export function FilterBar({ onClear }: { onClear?: () => void }) {
  const t = useT();
  const channel = useInbox((s) => s.channel);
  const priority = useInbox((s) => s.priority);
  const sourceId = useInbox((s) => s.sourceId);
  const setFilters = useInbox((s) => s.setFilters);
  const channels = useChannels().data ?? [];
  const sources = useSources().data ?? [];

  const active = channel !== "all" || priority !== "all" || sourceId !== "all";

  return (
    <div className="flex items-center gap-1.5 border-t border-line px-4 py-2">
      <Select
        aria-label={t("filter.byChannel")}
        value={channel}
        onChange={(e) => setFilters({ channel: e.target.value })}
        className="h-7 w-auto min-w-0 flex-1 rounded-md border-line bg-surface-muted px-2 text-[12px]"
      >
        <option value="all">{t("filter.allChannels")}</option>
        {channels.map((c) => (
          <option key={c.id} value={c.slug}>
            {c.name}
          </option>
        ))}
      </Select>
      <Select
        aria-label={t("filter.byPriority")}
        value={priority}
        onChange={(e) => setFilters({ priority: e.target.value })}
        className="h-7 w-auto min-w-0 flex-1 rounded-md border-line bg-surface-muted px-2 text-[12px]"
      >
        <option value="all">{t("filter.allPriorities")}</option>
        <option value="critical">{t("priority.critical")}</option>
        <option value="high">{t("priority.high")}</option>
        <option value="normal">{t("priority.normal")}</option>
        <option value="low">{t("priority.low")}</option>
      </Select>
      <Select
        aria-label={t("filter.bySource")}
        value={sourceId}
        onChange={(e) => setFilters({ sourceId: e.target.value })}
        className="h-7 hidden w-auto min-w-0 flex-1 rounded-md border-line bg-surface-muted px-2 text-[12px] sm:block"
      >
        <option value="all">{t("filter.allSources")}</option>
        {sources.map((s) => (
          <option key={s.id} value={s.id}>
            {s.name}
          </option>
        ))}
      </Select>
      {active && onClear ? (
        <Button variant="ghost" size="iconSm" onClick={onClear} aria-label={t("filter.clear")} title={t("filter.clear")}>
          <X className="size-3.5" />
        </Button>
      ) : (
        <Filter className="mx-1 size-3.5 shrink-0 text-ink-tertiary/60" aria-hidden />
      )}
    </div>
  );
}

export function SearchInput({ autoFocus }: { autoFocus?: boolean }) {
  const t = useT();
  const search = useInbox((s) => s.search);
  const setSearch = useInbox((s) => s.setSearch);
  return (
    <div className="relative">
      <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-ink-tertiary" />
      <input
        value={search}
        autoFocus={autoFocus}
        onChange={(e) => setSearch(e.target.value)}
        placeholder={t("list.searchPlaceholder")}
        aria-label={t("list.searchPlaceholder")}
        maxLength={200}
        className="h-8 w-full rounded-md border border-line-strong bg-surface-muted pl-8 pr-8 text-[13px] text-ink placeholder:text-ink-tertiary focus:border-brand focus:bg-surface focus:outline-none focus:ring-2 focus:ring-brand/20"
      />
      {search && (
        <button
          onClick={() => setSearch("")}
          className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-ink-tertiary hover:text-ink"
          aria-label={t("filter.clear")}
        >
          <X className="size-3.5" />
        </button>
      )}
    </div>
  );
}
