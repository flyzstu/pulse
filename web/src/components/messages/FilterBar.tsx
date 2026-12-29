import * as RadixDropdown from "@radix-ui/react-dropdown-menu";
import { Check, ChevronDown, Search, X } from "lucide-react";
import { Chip } from "@/components/ui/badge";
import { useInbox } from "@/stores/inbox";
import { useChannels, useTags } from "@/api/hooks";
import { useT, type TKey } from "@/i18n";
import { cn } from "@/utils";

const PRIORITY_OPTIONS: Array<{ value: string; key: TKey }> = [
  { value: "critical", key: "priority.critical" },
  { value: "high", key: "priority.high" },
  { value: "normal", key: "priority.normal" },
  { value: "low", key: "priority.low" },
];

interface MenuOption {
  value: string;
  label: string;
}

function FilterMenu({
  ariaLabel,
  label,
  active,
  selected,
  options,
  onSelect,
}: {
  ariaLabel: string;
  label: string;
  active: boolean;
  selected: string;
  options: MenuOption[];
  onSelect: (value: string) => void;
}) {
  return (
    <RadixDropdown.Root>
      <RadixDropdown.Trigger asChild>
        <Chip
          selected={active}
          aria-label={ariaLabel}
          trailingIcon={<ChevronDown className="size-3.5 opacity-70" aria-hidden="true" />}
        >
          {label}
        </Chip>
      </RadixDropdown.Trigger>
      <RadixDropdown.Portal>
        <RadixDropdown.Content
          sideOffset={6}
          align="start"
          className="z-50 min-w-44 overflow-hidden rounded-md3-xs border border-outline-variant bg-surface-high p-1 shadow-elev-3 animate-pop-in"
        >
          {options.map((opt) => (
            <RadixDropdown.Item
              key={opt.value}
              onSelect={() => onSelect(opt.value)}
              className="flex min-h-9 cursor-pointer items-center gap-2 rounded-sm px-2.5 py-1.5 text-body-md text-on-surface outline-none data-[highlighted]:bg-surface-highest"
            >
              <Check
                className={cn("size-4 shrink-0 text-primary", opt.value === selected ? "opacity-100" : "opacity-0")}
                aria-hidden="true"
              />
              <span className="truncate">{opt.label}</span>
            </RadixDropdown.Item>
          ))}
        </RadixDropdown.Content>
      </RadixDropdown.Portal>
    </RadixDropdown.Root>
  );
}

/** Inline filter controls: channel / priority as MD3 Filter Chips + DropdownMenu. */
export function FilterBar({ onClear }: { onClear?: () => void }) {
  const t = useT();
  const channel = useInbox((s) => s.channel);
  const priority = useInbox((s) => s.priority);
  const tag = useInbox((s) => s.tag);
  const setFilters = useInbox((s) => s.setFilters);
  const channels = useChannels().data ?? [];
  const tags = useTags(channel !== "all" ? channel : undefined).data ?? [];

  const channelActive = channel !== "all";
  const priorityActive = priority !== "all";
  const tagActive = tag !== "all";
  const active = channelActive || priorityActive || tagActive;

  const channelLabel = channels.find((c) => c.slug === channel)?.name ?? channel;
  const priorityLabel = priorityActive
    ? t(PRIORITY_OPTIONS.find((p) => p.value === priority)?.key ?? "priority.normal")
    : t("filter.allPriorities");

  const channelOptions: MenuOption[] = [
    { value: "all", label: t("filter.allChannels") },
    ...channels.map((c) => ({ value: c.slug, label: c.name })),
  ];
  const tagOptions: MenuOption[] = [
    { value: "all", label: t("filter.allTags") },
    ...tags.map((item) => ({
      value: item.tag,
      label: item.unread > 0 ? `#${item.tag} (${item.unread})` : `#${item.tag}`,
    })),
  ];
  const priorityOptions: MenuOption[] = [
    { value: "all", label: t("filter.allPriorities") },
    ...PRIORITY_OPTIONS.map((p) => ({ value: p.value, label: t(p.key) })),
  ];

  return (
    <div className="flex items-center gap-1.5 overflow-x-auto px-3 py-2">
      {(tags.length > 0 || tagActive) && (
        <FilterMenu
          ariaLabel={t("filter.byTag")}
          label={tagActive ? `#${tag}` : `${t("filters.tag")}: ${t("filter.allTags")}`}
          active={tagActive}
          selected={tag}
          options={tagOptions}
          onSelect={(v) => setFilters({ tag: v })}
        />
      )}
      <FilterMenu
        ariaLabel={t("filter.byChannel")}
        label={`${t("filters.channel")}: ${channelActive ? channelLabel : t("filter.allChannels")}`}
        active={channelActive}
        selected={channel}
        options={channelOptions}
        onSelect={(v) => setFilters({ channel: v })}
      />
      <FilterMenu
        ariaLabel={t("filter.byPriority")}
        label={`${t("filters.priority")}: ${priorityActive ? priorityLabel : t("filter.allPriorities")}`}
        active={priorityActive}
        selected={priority}
        options={priorityOptions}
        onSelect={(v) => setFilters({ priority: v })}
      />
      {active && onClear ? (
        <Chip
          className="px-2.5"
          onClick={onClear}
          aria-label={t("filter.clear")}
          title={t("filter.clear")}
          leadingIcon={<X className="size-3.5" aria-hidden="true" />}
        />
      ) : null}
    </div>
  );
}

/** MD3 Search Bar (pill, tonal surface, built-in search + clear icons). */
export function SearchInput({ autoFocus }: { autoFocus?: boolean }) {
  const t = useT();
  const search = useInbox((s) => s.search);
  const setSearch = useInbox((s) => s.setSearch);
  return (
    <div className="relative min-w-0 flex-1">
      <Search
        className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-on-surface-variant"
        aria-hidden="true"
      />
      <input
        value={search}
        autoFocus={autoFocus}
        onChange={(e) => setSearch(e.target.value)}
        placeholder={t("list.searchPlaceholder")}
        aria-label={t("list.searchPlaceholder")}
        maxLength={200}
        className="min-h-11 w-full rounded-full bg-surface-high pl-10 pr-10 text-title-md text-on-surface placeholder:text-on-surface-variant focus:outline-none focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:text-body-md"
      />
      {search && (
        <button
          type="button"
          onClick={() => setSearch("")}
          className="md-state-layer absolute right-1.5 top-1/2 flex size-8 -translate-y-1/2 items-center justify-center rounded-full text-on-surface-variant"
          aria-label={t("filter.clear")}
        >
          <X className="size-4" aria-hidden="true" />
        </button>
      )}
    </div>
  );
}
