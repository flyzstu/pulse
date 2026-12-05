import { memo, useRef } from "react";
import { Archive, Check, Star } from "lucide-react";
import { cn, timeAgo } from "@/utils";
import { useT, type TKey } from "@/i18n";
import type { Message, Priority } from "@/api/types";
import { SourceAvatar } from "@/components/common/meta";
import { PriorityDot } from "@/components/ui/badge";

const PRIORITY_KEY: Record<Priority, TKey> = {
  low: "priority.low",
  normal: "priority.normal",
  high: "priority.high",
  critical: "priority.critical",
};

interface Props {
  message: Message;
  channelName: string;
  selected: boolean;
  showReadState: boolean;
  onSelect: (id: string) => void;
  density: "comfortable" | "compact";
  enableSwipe?: boolean;
  swiped?: boolean;
  onSwipeChange?: (id: string | null) => void;
  onQuickToggleRead?: (message: Message) => void;
  onQuickArchive?: (message: Message) => void;
}

export const MessageListItem = memo(function MessageListItem({
  message,
  channelName,
  selected,
  showReadState,
  onSelect,
  density,
  enableSwipe = false,
  swiped = false,
  onSwipeChange,
  onQuickToggleRead,
  onQuickArchive,
}: Props) {
  const t = useT();
  const touchStart = useRef<{ x: number; y: number } | null>(null);
  const unread = showReadState && message.status === "unread";
  const compact = density === "compact";
  const archived = message.status === "archived";

  const handleTouchStart = (e: React.TouchEvent) => {
    if (!enableSwipe || e.touches.length !== 1) return;
    touchStart.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
  };

  const handleTouchEnd = (e: React.TouchEvent) => {
    if (!enableSwipe || !touchStart.current || e.changedTouches.length !== 1) return;
    const dx = e.changedTouches[0].clientX - touchStart.current.x;
    const dy = e.changedTouches[0].clientY - touchStart.current.y;
    touchStart.current = null;
    if (Math.abs(dx) < 36 || Math.abs(dx) < Math.abs(dy) * 1.2) return;
    if (dx < -36) onSwipeChange?.(message.id);
    else if (dx > 36 && swiped) onSwipeChange?.(null);
  };

  return (
    <li
      role="option"
      aria-selected={selected}
      className="relative overflow-hidden border-b border-line/70 last:border-b-0"
      onTouchStart={handleTouchStart}
      onTouchEnd={handleTouchEnd}
    >
      {enableSwipe && (
        <div className="absolute inset-y-0 right-0 z-0 flex">
          <button
            type="button"
            onClick={() => onQuickToggleRead?.(message)}
            className="flex w-[64px] flex-col items-center justify-center gap-0.5 bg-brand text-[11px] font-semibold text-white"
            aria-label={message.status === "unread" ? t("detail.markRead") : t("detail.markUnread")}
          >
            <Check className="size-4" />
            <span>{message.status === "unread" ? t("list.title.read") : t("list.title.unread")}</span>
          </button>
          <button
            type="button"
            onClick={() => onQuickArchive?.(message)}
            className="flex w-[64px] flex-col items-center justify-center gap-0.5 bg-ink-secondary text-[11px] font-semibold text-white"
            aria-label={t("detail.archive")}
          >
            <Archive className="size-4" />
            <span>{t("detail.archive")}</span>
          </button>
        </div>
      )}

      <button
        type="button"
        onClick={() => {
          if (swiped) {
            onSwipeChange?.(null);
            return;
          }
          onSelect(message.id);
        }}
        className={cn(
          "group relative z-10 flex w-full items-start gap-2.5 bg-surface px-4 text-left transition-transform duration-200 ease-out",
          compact ? "py-2" : "py-3",
          selected ? "bg-active" : "hover:bg-hover active:bg-active",
          swiped && "-translate-x-[128px]",
        )}
      >
        {selected ? (
          <span className="absolute inset-y-0 left-0 w-[3px] rounded-r bg-brand" aria-hidden />
        ) : message.priority === "critical" ? (
          <span className="absolute inset-y-2 left-0 w-[3px] rounded-r bg-danger" aria-hidden />
        ) : message.priority === "high" ? (
          <span className="absolute inset-y-2 left-0 w-[3px] rounded-r bg-warning" aria-hidden />
        ) : null}

        <span className={cn("mt-[3px] shrink-0", unread && "mt-[7px]")}>
          {unread ? (
            <span className="block size-[8px] rounded-full bg-brand" aria-label={t("item.unread")} />
          ) : (
            <SourceAvatar source={message.source.name} className="size-[26px] rounded-lg" />
          )}
        </span>

        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-1.5">
            <span
              className={cn(
                "min-w-0 flex-1 truncate text-base",
                unread ? "font-semibold text-ink" : "font-medium text-ink-secondary",
                archived && "line-through decoration-line-strong",
              )}
            >
              {message.title}
            </span>
            <span className="shrink-0 text-xs tabular-nums text-ink-tertiary">
              {timeAgo(message.created_at)}
            </span>
          </span>
          {!compact && (
            <span className="mt-0.5 flex items-center gap-1.5">
              <span className="min-w-0 flex-1 truncate text-sm leading-snug text-ink-secondary">
                {summaryOf(message.body)}
              </span>
            </span>
          )}
          <span className="mt-1 flex items-center gap-1.5">
            <span className="truncate text-xs text-ink-tertiary">{message.source.name}</span>
            <span className="text-xs text-ink-tertiary/60">·</span>
            <span className="shrink-0 truncate text-xs text-ink-tertiary">{channelName}</span>
            <span className="ml-auto flex shrink-0 items-center gap-1.5">
              {archived && <span className="text-[10px] text-ink-tertiary">{t("detail.archivedBadge")}</span>}
              {message.starred && <Star className="size-3 fill-warning text-warning" />}
              <PriorityDot
                priority={message.priority}
                label={t("item.priorityAria", { p: t(PRIORITY_KEY[message.priority]) })}
              />
            </span>
          </span>
        </span>
      </button>
    </li>
  );
});

function summaryOf(body: string | null | undefined): string {
  if (!body) return "";
  const text = body.replace(/```[\s\S]*?```/g, " ").replace(/[#*`>\-]+/g, "").replace(/\s+/g, " ").trim();
  return text.length > 110 ? text.slice(0, 109).trimEnd() + "…" : text;
}
