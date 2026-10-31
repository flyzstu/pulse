import { useEffect, useState } from "react";
import { Archive, ArchiveRestore, BellOff, BellRing, ChevronLeft, Copy, Star, Trash2 } from "lucide-react";
import type { Message, Priority } from "@/api/types";
import { formatDateTime } from "@/utils";
import { useUpdateMessage, useDeleteMessage } from "@/api/hooks";
import { useLocalPrefs } from "@/stores/settings";
import { toast } from "@/stores/toasts";
import { useT, type TKey } from "@/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/primitives";
import { Markdown } from "@/components/messages/Markdown";
import { PayloadViewer } from "@/components/messages/PayloadViewer";
import { SourceAvatar } from "@/components/common/meta";
import { useChannels } from "@/api/hooks";
import { cn } from "@/utils";

const PRIORITY_KEY: Record<Priority, TKey> = {
  low: "priority.low",
  normal: "priority.normal",
  high: "priority.high",
  critical: "priority.critical",
};

const PRIORITY_VARIANT: Record<Priority, "low" | "normal" | "high" | "critical"> = {
  low: "low",
  normal: "normal",
  high: "high",
  critical: "critical",
};

interface Props {
  /** Message from the list cache; detail falls back to its own GET. */
  message?: Message;
  onBack?: () => void;
  showBack?: boolean;
}

/**
 * Contract status transitions:
 *   unread -> read; read -> unread; unread|read -> archived; archived -> unread|read.
 */
export function MessageDetail({ message: listMessage, onBack, showBack }: Props) {
  const t = useT();
  const [confirmDelete, setConfirmDelete] = useState(false);
  const update = useUpdateMessage();
  const remove = useDeleteMessage();
  const timeFormat = useLocalPrefs((s) => s.timeFormat);
  const markReadOnOpen = useLocalPrefs((s) => s.markReadOnOpen);

  const message = listMessage;

  if (!message) {
    return (
      <div className="flex h-full flex-col items-center justify-center px-6 text-center">
        <p className="text-[14px] font-medium text-ink">{t("detail.loadFailed")}</p>
        {showBack && onBack ? (
          <Button variant="secondary" className="mt-4" onClick={onBack}>
            <ChevronLeft className="size-4" /> {t("detail.backToInbox")}
          </Button>
        ) : null}
      </div>
    );
  }

  const isUnread = message.status === "unread";
  const isArchived = message.status === "archived";
  const channels = useChannels().data;
  const channelName = channels?.find((c) => c.slug === message.channel)?.name ?? message.channel;

  const patch = (input: { status?: Message["status"]; starred?: boolean }) =>
    update.mutate({ id: message.id, input });

  const priorityVariant = PRIORITY_VARIANT[message.priority];

  return (
    <article className="flex h-full min-w-0 flex-col bg-surface">
      <header className="border-b border-line px-4 pb-3 pt-3 md:px-6 md:pt-5">
        <div className="flex items-start gap-1.5">
          {showBack && onBack && (
            <button
              onClick={onBack}
              className="mr-1 -mt-1 flex size-9 shrink-0 items-center justify-center rounded-full text-ink-secondary hover:bg-hover active:bg-active"
              aria-label={t("detail.backToInbox")}
            >
              <ChevronLeft className="size-5" />
            </button>
          )}
          <SourceAvatar source={message.source.name} className="mt-0.5 size-8 shrink-0 [&_svg]:size-4" />
          <div className="min-w-0 flex-1 pt-0.5">
            <div className="truncate text-[13px] font-medium text-ink">{message.source.name}</div>
            <div className="whitespace-nowrap text-[11.5px] text-ink-tertiary">
              {formatDateTime(message.created_at, timeFormat)}
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-0.5">
            <IconButton
              label={isUnread ? t("detail.markUnread") : t("detail.markRead")}
              disabled={update.isPending}
              onClick={() => {
                patch({ status: isUnread ? "read" : "unread" });
                toast(isUnread ? t("toast.markedRead") : t("toast.markedUnread"));
              }}
            >
              {isUnread ? <BellRing className="size-4" /> : <BellOff className="size-4" />}
            </IconButton>
            <IconButton
              label={message.starred ? t("detail.unstar") : t("detail.star")}
              disabled={update.isPending}
              onClick={() => {
                patch({ starred: !message.starred });
                toast(message.starred ? t("toast.unstarred") : t("toast.starred"));
              }}
              className={message.starred ? "text-warning hover:text-warning" : undefined}
            >
              <Star className={cn("size-4", message.starred && "fill-warning")} />
            </IconButton>
            <IconButton
              label={isArchived ? t("detail.unarchive") : t("detail.archive")}
              disabled={update.isPending}
              onClick={() => {
                patch({ status: isArchived ? "unread" : "archived" });
                toast(isArchived ? t("toast.unarchived") : t("toast.archived"));
              }}
            >
              {isArchived ? <ArchiveRestore className="size-4" /> : <Archive className="size-4" />}
            </IconButton>
            <IconButton
              label={t("detail.delete")}
              disabled={remove.isPending}
              onClick={() => setConfirmDelete(true)}
              className="hover:text-danger"
            >
              <Trash2 className="size-4" />
            </IconButton>
          </div>
        </div>

        <h1 className="mt-3 text-[16.5px] font-semibold leading-snug text-ink md:text-[18px]">
          {message.title}
        </h1>

        <div className="mt-2 flex flex-wrap items-center gap-1.5">
          <Badge variant={priorityVariant}>{t(PRIORITY_KEY[message.priority])}</Badge>
          <Badge>{channelName}</Badge>
          {isArchived && <Badge variant="neutral">{t("detail.archivedBadge")}</Badge>}
          <button
            onClick={() => {
              navigator.clipboard?.writeText(message.id).then(
                () => toast(t("toast.idCopied")),
                () => toast(t("toast.copyFailed"), { tone: "error" }),
              );
            }}
            className="ml-auto inline-flex items-center gap-1 rounded-full border border-line px-2 py-px font-mono text-[11px] text-ink-tertiary transition-colors hover:border-line-strong hover:text-ink-secondary"
            title={t("detail.copyIdTitle")}
          >
            <Copy className="size-3" />
            {message.id}
          </button>
        </div>
      </header>

      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-4 md:px-6 md:pb-8">
        {message.body ? <Markdown content={message.body} /> : null}
        {message.payload && Object.keys(message.payload).length > 0 ? (
          <div className="mt-5">
            <PayloadViewer payload={message.payload} messageId={message.id} />
          </div>
        ) : null}
        {markReadOnOpen && isUnread && (
          <AutoMarkRead messageId={message.id} onMark={() => patch({ status: "read" })} />
        )}
      </div>

      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={t("detail.deleteTitle")}
        description={t("detail.deleteDesc")}
        confirmLabel={t("detail.delete")}
        destructive
        onConfirm={() => {
          remove.mutate(message.id, {
            onSuccess: () => {
              toast(t("toast.deleted"));
              onBack?.();
            },
            onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
          });
        }}
      />
    </article>
  );
}

/** Marks the message read shortly after opening (local preference). */
function AutoMarkRead({ messageId, onMark }: { messageId: string; onMark: () => void }) {
  useEffect(() => {
    const timer = window.setTimeout(onMark, 800);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [messageId]);
  return null;
}

function IconButton({
  label,
  onClick,
  disabled,
  children,
  className,
}: {
  label: string;
  onClick: () => void;
  disabled?: boolean;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <button
      onClick={onClick}
      disabled={disabled}
      title={label}
      aria-label={label}
      className={cn(
        "flex size-8 items-center justify-center rounded-md text-ink-tertiary transition-colors duration-150 hover:bg-hover hover:text-ink active:bg-active disabled:pointer-events-none disabled:opacity-45",
        className,
      )}
    >
      {children}
    </button>
  );
}
