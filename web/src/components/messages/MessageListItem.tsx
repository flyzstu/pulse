import { memo, useRef } from "react";
import { Archive, Check, Star } from "lucide-react";
import { cn, timeAgo } from "@/utils";
import { useT, type TKey } from "@/i18n";
import type { Message, Priority } from "@/api/types";
import { SourceAvatar } from "@/components/common/meta";
import { Badge, PriorityDot } from "@/components/ui/badge";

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
  variant: "desktop" | "mobile";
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
  variant,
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
  const desktop = variant === "desktop";
  const isHighPriority = message.priority === "critical" || message.priority === "high";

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
      className="relative overflow-hidden"
      onTouchStart={handleTouchStart}
      onTouchEnd={handleTouchEnd}
    >
      {enableSwipe && (
        <div className="absolute inset-y-0 right-0 z-0 flex">
          <button
            type="button"
            onClick={() => onQuickToggleRead?.(message)}
            className="flex w-16 flex-col items-center justify-center gap-0.5 bg-primary text-label-sm font-semibold text-on-primary"
            aria-label={message.status === "unread" ? t("detail.markRead") : t("detail.markUnread")}
          >
            <Check className="size-4" aria-hidden="true" />
            <span>{message.status === "unread" ? t("list.title.read") : t("list.title.unread")}</span>
          </button>
          <button
            type="button"
            onClick={() => onQuickArchive?.(message)}
            className="flex w-16 flex-col items-center justify-center gap-0.5 bg-secondary text-label-sm font-semibold text-on-secondary"
            aria-label={t("detail.archive")}
          >
            <Archive className="size-4" aria-hidden="true" />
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
          "group md-state-layer relative z-10 flex w-full items-start gap-3 text-left transition-transform duration-200 ease-out",
          compact ? "py-2" : "py-3",
          desktop
            ? "mx-2 w-[calc(100%-1rem)] rounded-2xl px-3"
            : "px-4",
          selected
            ? "bg-secondary-container text-on-secondary-container"
            : desktop
              ? "bg-surface-low text-on-surface"
              : "bg-surface text-on-surface",
          swiped && "-translate-x-[128px]",
        )}
      >
        <span className="relative shrink-0">
          <SourceAvatar
            source={message.source.name}
            className={cn(desktop ? "size-9" : "size-8", desktop && "[&_svg]:size-5")}
          />
          {unread && (
            <span
              className={cn(
                "absolute -right-0.5 -top-0.5 size-2 rounded-full bg-primary ring-2",
                selected ? "ring-secondary-container" : desktop ? "ring-surface-low" : "ring-surface",
              )}
              aria-hidden="true"
            />
          )}
        </span>

        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-1.5">
            <span
              className={cn(
                "min-w-0 flex-1 truncate text-title-sm leading-5",
                unread || selected ? "font-semibold" : "font-medium",
                selected ? "text-on-secondary-container" : unread ? "text-on-surface" : "text-on-surface-variant",
                archived && "line-through decoration-outline",
              )}
            >
              {message.title}
            </span>
            <span
              className={cn(
                "shrink-0 text-xs tabular-nums",
                selected ? "text-on-secondary-container/80" : "text-on-surface-variant",
              )}
            >
              {timeAgo(message.created_at)}
            </span>
          </span>
          {!compact && (
            <span
              className={cn(
                "mt-0.5 block truncate text-body-md leading-snug",
                selected ? "text-on-secondary-container/80" : "text-on-surface-variant",
              )}
            >
              {summaryOf(message.body)}
            </span>
          )}
          <span className="mt-1.5 flex items-center gap-1.5">
            <span
              className={cn(
                "truncate text-xs",
                selected ? "text-on-secondary-container/80" : "text-on-surface-variant",
              )}
            >
              {message.source.name}
            </span>
            <span className={selected ? "text-xs text-on-secondary-container/60" : "text-xs text-on-surface-variant/60"}>
              ·
            </span>
            <span
              className={cn(
                "shrink-0 truncate text-xs",
                selected ? "text-on-secondary-container/80" : "text-on-surface-variant",
              )}
            >
              {channelName}
            </span>
            {(message.tags ?? []).slice(0, 3).map((tag) => (
              <span
                key={tag}
                className={cn(
                  "shrink-0 rounded-full px-1.5 py-0 text-[10px] leading-4",
                  selected
                    ? "bg-on-secondary-container/15 text-on-secondary-container"
                    : "bg-primary-container/60 text-on-primary-container",
                )}
              >
                #{tag}
              </span>
            ))}
            <span className="ml-auto flex shrink-0 items-center gap-1.5">
              {archived && (
                <span className={cn("text-label-sm", selected ? "text-on-secondary-container/80" : "text-on-surface-variant")}>
                  {t("detail.archivedBadge")}
                </span>
              )}
              {message.starred && <Star className="size-3.5 fill-warning text-warning" aria-hidden="true" />}
              {isHighPriority ? (
                <Badge
                  variant={message.priority === "critical" ? "critical" : "high"}
                  className="px-1.5 py-0 text-label-sm leading-4"
                >
                  {t(PRIORITY_KEY[message.priority])}
                </Badge>
              ) : (
                <PriorityDot
                  priority={message.priority}
                  label={t("item.priorityAria", { p: t(PRIORITY_KEY[message.priority]) })}
                />
              )}
            </span>
          </span>
        </span>

        {!desktop && (
          <span
            className="pointer-events-none absolute bottom-0 left-[60px] right-0 h-px bg-outline-variant/50"
            aria-hidden="true"
          />
        )}
      </button>
    </li>
  );
});

function summaryOf(body: string | null | undefined): string {
  if (!body) return "";
  const text = body.replace(/```[\s\S]*?```/g, " ").replace(/[#*`>\-]+/g, "").replace(/\s+/g, " ").trim();
  return text.length > 110 ? text.slice(0, 109).trimEnd() + "…" : text;
}
