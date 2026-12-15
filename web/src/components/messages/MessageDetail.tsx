import { useEffect, useRef, useState } from "react";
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
  /** Whether opening this unread message should trigger AutoMarkRead. */
  autoMarkRead?: boolean;
}

/**
 * Contract status transitions:
 *   unread -> read; read -> unread; unread|read -> archived; archived -> unread|read.
 */
export function MessageDetail({ message: listMessage, onBack, showBack, autoMarkRead = true }: Props) {
  const t = useT();
  const [confirmDelete, setConfirmDelete] = useState(false);
  const suppressedAutoReadRef = useRef<string | null>(null);
  const autoMarkedRef = useRef<string | null>(null);
  const update = useUpdateMessage();
  const remove = useDeleteMessage();
  const timeFormat = useLocalPrefs((s) => s.timeFormat);
  const markReadOnOpen = useLocalPrefs((s) => s.markReadOnOpen);
  const channels = useChannels().data;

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
  const channelName = channels?.find((c) => c.slug === message.channel)?.name ?? message.channel;

  const patch = (
    input: { status?: Message["status"]; starred?: boolean },
    successMessage?: string,
  ) =>
    update.mutate(
      { id: message.id, input },
      {
        onSuccess: () => {
          if (successMessage) toast(successMessage);
        },
        onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
      },
    );

  const priorityVariant = PRIORITY_VARIANT[message.priority];

  const handleToggleRead = () => {
    if (!isUnread) {
      // User explicitly marked this open message as unread — prevent
      // AutoMarkRead from flipping it right back to read.
      suppressedAutoReadRef.current = message.id;
    } else if (suppressedAutoReadRef.current === message.id) {
      suppressedAutoReadRef.current = null;
    }
    patch(
      { status: isUnread ? "read" : "unread" },
      isUnread ? t("toast.markedRead") : t("toast.markedUnread"),
    );
  };

  const handleToggleStar = () =>
    patch(
      { starred: !message.starred },
      message.starred ? t("toast.unstarred") : t("toast.starred"),
    );

  const handleToggleArchive = () =>
    patch(
      { status: isArchived ? "unread" : "archived" },
      isArchived ? t("toast.unarchived") : t("toast.archived"),
    );

  return (
    <article className="flex h-full min-w-0 flex-col bg-surface">
      {/* Mobile full-screen translucent navigation bar (replaces global TopBar + TabBar). */}
      {showBack && onBack ? (
        <div className="sticky top-0 z-20 flex items-center justify-between gap-2 border-b border-line/80 bg-surface/85 px-2 pb-1.5 pt-[calc(env(safe-area-inset-top)+6px)] backdrop-blur-xl md:hidden">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex h-10 items-center gap-0.5 rounded-full pl-1 pr-3 text-base font-medium text-brand hover:bg-hover active:bg-active"
            aria-label={t("detail.backToInbox")}
          >
            <ChevronLeft className="size-5" />
            <span>{t("nav.inbox")}</span>
          </button>
          <div className="flex items-center gap-0.5">
            <HeaderActions
              isUnread={isUnread}
              isArchived={isArchived}
              starred={message.starred}
              updatePending={update.isPending}
              removePending={remove.isPending}
              onToggleRead={handleToggleRead}
              onToggleStar={handleToggleStar}
              onToggleArchive={handleToggleArchive}
              onDelete={() => setConfirmDelete(true)}
            />
          </div>
        </div>
      ) : null}

      <header className="border-b border-line px-4 pb-3 pt-3.5 md:px-6 md:pt-5">
        <div className="flex items-start gap-2.5">
          <SourceAvatar source={message.source.name} className="mt-0.5 size-9 shrink-0 rounded-xl [&_svg]:size-4" />
          <div className="min-w-0 flex-1 pt-0.5">
            <div className="truncate text-base font-semibold text-ink">{message.source.name}</div>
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
              onToggleRead={handleToggleRead}
              onToggleStar={handleToggleStar}
              onToggleArchive={handleToggleArchive}
              onDelete={() => setConfirmDelete(true)}
            />
          </div>
        </div>

        <h1 className="mt-3 text-lg font-bold leading-snug tracking-tight text-ink md:text-xl">
          {message.title}
        </h1>

        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
          <Badge variant={priorityVariant}>{t(PRIORITY_KEY[message.priority])}</Badge>
          <Badge>{channelName}</Badge>
          {isArchived && <Badge variant="neutral">{t("detail.archivedBadge")}</Badge>}
          <button
            type="button"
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
            <span className="max-w-[110px] truncate sm:max-w-none">{message.id}</span>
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
        {autoMarkRead &&
          markReadOnOpen &&
          isUnread &&
          suppressedAutoReadRef.current !== message.id &&
          autoMarkedRef.current !== message.id && (
            <AutoMarkRead
              messageId={message.id}
              onMark={() => {
                autoMarkedRef.current = message.id;
                patch({ status: "read" });
              }}
            />
          )}
      </div>
      <ReplyComposer key={message.id} messageId={message.id} />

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
    const timer = window.setTimeout(onMark, 400);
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

/** Bottom-anchored iOS Messages-style reply input; Enter sends (IME-safe), Shift+Enter inserts newline. */
function ReplyComposer({ messageId }: { messageId: string }) {
  const t = useT();
  const qc = useQueryClient();
  const [draft, setDraft] = useState("");
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const submit = useCreateReply();
  const send = () => {
    const body = draft.trim();
    if (!body || submit.isPending) return;
    submit.mutate(
      { messageId, body },
      {
        onSuccess: () => {
          setDraft("");
          if (textareaRef.current) textareaRef.current.style.height = "";
          void qc.invalidateQueries({ queryKey: ["message", messageId, "replies"] });
        },
        onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
      },
    );
  };
  return (
    <div className="border-t border-line/80 bg-surface/90 px-3 pt-2.5 pb-[calc(env(safe-area-inset-bottom)+10px)] backdrop-blur-xl md:px-6 md:py-3">
      <div className="flex items-end gap-2">
        <Textarea
          ref={textareaRef}
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            const el = e.currentTarget;
            el.style.height = "auto";
            el.style.height = Math.min(el.scrollHeight, 160) + "px";
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              send();
            }
          }}
          placeholder={t("detail.replyPlaceholder")}
          rows={1}
          className="max-h-40 min-h-10 flex-1 resize-none rounded-2xl bg-bg/70 px-3.5 py-2"
        />
        <Button
          variant="primary"
          disabled={!draft.trim() || submit.isPending}
          onClick={send}
          className="size-10 shrink-0 rounded-full p-0"
          aria-label={t("detail.replySend")}
        >
          <SendHorizontal className="size-4" />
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
        label={isUnread ? t("detail.markRead") : t("detail.markUnread")}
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
