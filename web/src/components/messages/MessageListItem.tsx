import { memo } from "react";
import { Star } from "lucide-react";
import { cn, timeAgo } from "@/utils";
import { useT, type TKey } from "@/i18n";
import type { Message, Priority } from "@/api/types";
import { SourceAvatar } from "@/components/common/meta";
import { useChannels } from "@/api/hooks";
import { PriorityDot } from "@/components/ui/badge";

const PRIORITY_KEY: Record<Priority, TKey> = {
  low: "priority.low",
  normal: "priority.normal",
  high: "priority.high",
  critical: "priority.critical",
};

interface Props {
  message: Message;
  selected: boolean;
  showReadState: boolean;
  onSelect: (id: string) => void;
  density: "comfortable" | "compact";
}

export const MessageListItem = memo(function MessageListItem({
  message,
  selected,
  showReadState,
  onSelect,
  density,
}: Props) {
  const t = useT();
  const channels = useChannels().data;
  const unread = showReadState && message.status === "unread";
  const compact = density === "compact";
  const channelName = channels?.find((c) => c.slug === message.channel)?.name ?? message.channel;
  const archived = message.status === "archived";

  return (
    <li role="option" aria-selected={selected}>
      <button
        onClick={() => onSelect(message.id)}
        className={cn(
          "group relative flex w-full items-start gap-2.5 border-b border-line/70 px-4 text-left transition-colors duration-150",
          compact ? "py-2" : "py-2.5",
          selected ? "bg-active" : "hover:bg-hover",
        )}
      >
        {selected && <span className="absolute inset-y-0 left-0 w-[2.5px] rounded-r bg-brand" aria-hidden />}
        <span className={cn("mt-[3px]", unread && "mt-[7px]")}>
          {unread ? (
            <span className="block size-[7px] rounded-full bg-brand" aria-label={t("item.unread")} />
          ) : (
            <SourceAvatar source={message.source.name} className="size-[26px]" />
          )}
        </span>

        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-1.5">
            <span
              className={cn(
                "min-w-0 flex-1 truncate text-[13.5px]",
                unread ? "font-semibold text-ink" : "font-medium text-ink/90",
                archived && "line-through decoration-line-strong",
              )}
            >
              {message.title}
            </span>
            <span className="shrink-0 text-[11px] tabular-nums text-ink-tertiary">
              {timeAgo(message.created_at)}
            </span>
          </span>
          {!compact && (
            <span className="mt-0.5 flex items-center gap-1.5">
              <span className="min-w-0 flex-1 truncate text-[12.5px] leading-snug text-ink-secondary">
                {summaryOf(message.body)}
              </span>
            </span>
          )}
          <span className="mt-1 flex items-center gap-2">
            <span className="truncate text-[11.5px] text-ink-tertiary">{message.source.name}</span>
            <span className="text-[11px] text-ink-tertiary/70">·</span>
            <span className="shrink-0 truncate text-[11px] text-ink-tertiary">{channelName}</span>
            <span className="ml-auto flex shrink-0 items-center gap-1.5">
              {archived && <span className="text-[10.5px] text-ink-tertiary">{t("detail.archivedBadge")}</span>}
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
