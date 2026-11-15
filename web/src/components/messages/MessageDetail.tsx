import { useEffect, useState } from "react";
import { Archive, ArchiveRestore, BellOff, BellRing, Bot, ChevronLeft, Copy, SendHorizontal, Star, Trash2, User } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import type { Message, Priority } from "@/api/types";
import { formatDateTime } from "@/utils";
import { useUpdateMessage, useDeleteMessage, useReplies, useCreateReply } from "@/api/hooks";
import { useLocalPrefs } from "@/stores/settings";
import { toast } from "@/stores/toasts";
import { useT, type TKey } from "@/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/input";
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
        <p className="text-base font-medium text-ink">{t("detail.loadFailed")}</p>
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
        {/* Row 1: back + source identity. Actions move to their own row below
            on mobile so five 44px targets never fight the identity block for
            width; on md+ they fit back onto one row. */}
        <div className="flex items-start gap-1.5">
          {showBack && onBack && (
            <button
              onClick={onBack}
              className="-ml-2 mr-0.5 -mt-1.5 flex size-11 shrink-0 items-center justify-center rounded-full text-ink-secondary hover:bg-hover active:bg-active"
              aria-label={t("detail.backToInbox")}
            >
              <ChevronLeft className="size-5" />
            </button>
          )}
          <SourceAvatar source={message.source.name} className="mt-0.5 size-8 shrink-0 [&_svg]:size-4" />
          <div className="min-w-0 flex-1 pt-0.5">
            <div className="truncate text-base font-medium text-ink">{message.source.name}</div>
            <div className="whitespace-nowrap text-xs text-ink-tertiary">
              {formatDateTime(message.created_at, timeFormat)}
            </div>
          </div>
          <div className="hidden shrink-0 items-center gap-0.5 md:flex">
            <HeaderActions
              isUnread={isUnread}
              isArchived={isArchived}
              starred={message.starred}
              updatePending={update.isPending}
              removePending={remove.isPending}
              onToggleRead={() => {
                patch({ status: isUnread ? "read" : "unread" });
                toast(isUnread ? t("toast.markedRead") : t("toast.markedUnread"));
              }}
              onToggleStar={() => {
                patch({ starred: !message.starred });
                toast(message.starred ? t("toast.unstarred") : t("toast.starred"));
              }}
              onToggleArchive={() => {
                patch({ status: isArchived ? "unread" : "archived" });
                toast(isArchived ? t("toast.unarchived") : t("toast.archived"));
              }}
              onDelete={() => setConfirmDelete(true)}
            />
          </div>
        </div>

        <h1 className="mt-3 text-lg font-semibold leading-snug text-ink md:text-xl">
          {message.title}
        </h1>

        {/* Row 2 (mobile only): the same actions, full-width tap row. */}
        <div className="mt-1 flex items-center justify-end gap-0.5 md:hidden">
          <HeaderActions
            isUnread={isUnread}
            isArchived={isArchived}
            starred={message.starred}
            updatePending={update.isPending}
            removePending={remove.isPending}
            onToggleRead={() => {
              patch({ status: isUnread ? "read" : "unread" });
              toast(isUnread ? t("toast.markedRead") : t("toast.markedUnread"));
            }}
            onToggleStar={() => {
              patch({ starred: !message.starred });
              toast(message.starred ? t("toast.unstarred") : t("toast.starred"));
            }}
            onToggleArchive={() => {
              patch({ status: isArchived ? "unread" : "archived" });
              toast(isArchived ? t("toast.unarchived") : t("toast.archived"));
            }}
            onDelete={() => setConfirmDelete(true)}
          />
        </div>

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
            className="ml-auto inline-flex items-center gap-1 rounded-full border border-line px-2 py-px font-mono text-xs text-ink-tertiary transition-colors hover:border-line-strong hover:text-ink-secondary"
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
          <div className="mt-6">
            <PayloadViewer payload={message.payload} messageId={message.id} />
          </div>
        ) : null}
        <ReplyThread messageId={message.id} />
        {markReadOnOpen && isUnread && (
          <AutoMarkRead messageId={message.id} onMark={() => patch({ status: "read" })} />
        )}
      </div>
      {/* Mobile: the fixed tab bar (62px + safe area) overlaps this panel; pad the
          composer above it. Desktop has no tab bar, so only pad below md. */}
      <div className="max-md:pb-[calc(62px+env(safe-area-inset-bottom))]">
        <ReplyComposer messageId={message.id} />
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

/** Ascending thread under the message; `message.replied` WS events revalidate. */
function ReplyThread({ messageId }: { messageId: string }) {
  const t = useT();
  const timeFormat = useLocalPrefs((s) => s.timeFormat);
  const replies = useReplies(messageId);
  const pages = replies.data?.pages ?? [];
  const total = pages.reduce((n, page) => n + page.data.length, 0);

  if (total === 0 && !replies.isLoading) return null;

  return (
    <div className="mt-6 border-t border-line pt-4">
      <h2 className="text-sm font-medium uppercase tracking-wide text-ink-tertiary">
        {t("detail.replies")} ({total})
      </h2>
      <ul className="mt-3 space-y-3">
        {pages.flatMap((page) => page.data).map((reply) => (
          <li key={reply.id} className="flex gap-2.5">
            <span
              className={cn(
                "mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-full text-[10px] font-semibold uppercase",
                reply.author_kind === "agent"
                  ? "bg-accent/15 text-accent"
                  : "bg-hover text-ink-secondary",
              )}
              title={reply.author_kind === "agent" ? t("detail.replyAgent") : t("detail.replyUser")}
            >
              {reply.author_kind === "agent" ? <Bot className="size-3.5" /> : <User className="size-3.5" />}
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex items-baseline gap-2">
                <span className="truncate text-sm font-medium text-ink">{reply.author_label}</span>
                <span className="whitespace-nowrap text-xs text-ink-tertiary">
                  {formatDateTime(reply.created_at, timeFormat)}
                </span>
              </div>
              <p className="mt-0.5 whitespace-pre-wrap break-words text-base leading-relaxed text-ink-secondary">
                {reply.body}
              </p>
            </div>
          </li>
        ))}
      </ul>
      {replies.hasNextPage && (
        <button
          onClick={() => void replies.fetchNextPage()}
          disabled={replies.isFetchingNextPage}
          className="mt-3 text-sm font-medium text-accent hover:underline disabled:opacity-50"
        >
          {t("detail.repliesMore")}
        </button>
      )}
    </div>
  );
}

/** Bottom-anchored reply input; Enter sends, Shift+Enter is a newline. */
function ReplyComposer({ messageId }: { messageId: string }) {
  const t = useT();
  const qc = useQueryClient();
  const [draft, setDraft] = useState("");
  const submit = useCreateReply();
  const send = () => {
    const body = draft.trim();
    if (!body || submit.isPending) return;
    submit.mutate(
      { messageId, body },
      {
        onSuccess: () => {
          setDraft("");
          void qc.invalidateQueries({ queryKey: ["message", messageId, "replies"] });
        },
        onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
      },
    );
  };
  return (
    <div className="border-t border-line px-4 py-3 md:px-6">
      <div className="flex items-end gap-2">
        <Textarea
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            // Auto-grow up to the max height; falls back gracefully where
            // field-sizing is unsupported (the box just stays at min height).
            const el = e.currentTarget;
            el.style.height = "auto";
            el.style.height = Math.min(el.scrollHeight, 160) + "px";
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              send();
            }
          }}
          placeholder={t("detail.replyPlaceholder")}
          rows={1}
          className="max-h-40 min-h-11 flex-1 resize-none"
        />
        <Button
          variant="primary"
          disabled={!draft.trim() || submit.isPending}
          onClick={send}
          className="size-11 shrink-0 p-0"
          aria-label={t("detail.replySend")}
        >
          <SendHorizontal className="size-5" />
        </Button>
      </div>
    </div>
  );
}

/** The four message actions, shared by the desktop header row and the mobile action row. */
function HeaderActions({
  isUnread,
  isArchived,
  starred,
  updatePending,
  removePending,
  onToggleRead,
  onToggleStar,
  onToggleArchive,
  onDelete,
}: {
  isUnread: boolean;
  isArchived: boolean;
  starred: boolean;
  updatePending: boolean;
  removePending: boolean;
  onToggleRead: () => void;
  onToggleStar: () => void;
  onToggleArchive: () => void;
  onDelete: () => void;
}) {
  const t = useT();
  return (
    <>
      <IconButton
        label={isUnread ? t("detail.markUnread") : t("detail.markRead")}
        disabled={updatePending}
        onClick={onToggleRead}
      >
        {isUnread ? <BellRing className="size-4" /> : <BellOff className="size-4" />}
      </IconButton>
      <IconButton
        label={starred ? t("detail.unstar") : t("detail.star")}
        disabled={updatePending}
        onClick={onToggleStar}
        className={starred ? "text-warning hover:text-warning" : undefined}
      >
        <Star className={cn("size-4", starred && "fill-warning")} />
      </IconButton>
      <IconButton
        label={isArchived ? t("detail.unarchive") : t("detail.archive")}
        disabled={updatePending}
        onClick={onToggleArchive}
      >
        {isArchived ? <ArchiveRestore className="size-4" /> : <Archive className="size-4" />}
      </IconButton>
      <IconButton
        label={t("detail.delete")}
        disabled={removePending}
        onClick={onDelete}
        className="hover:text-danger"
      >
        <Trash2 className="size-4" />
      </IconButton>
    </>
  );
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
        "flex size-11 items-center justify-center rounded-md text-ink-tertiary transition-colors duration-150 hover:bg-hover hover:text-ink active:bg-active disabled:pointer-events-none disabled:opacity-45",
        className,
      )}
    >
      {children}
    </button>
  );
}
