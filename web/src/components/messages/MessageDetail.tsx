import { useEffect, useRef, useState } from "react";
import { Archive, ArchiveRestore, BellOff, BellRing, Bot, ChevronLeft, Copy, SendHorizontal, Star, Trash2, User } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import type { Message, Priority } from "@/api/types";
import { formatDateTime } from "@/utils";
import { useUpdateMessage, useDeleteMessage, useReplies, useCreateReply } from "@/api/hooks";
import { useLocalPrefs } from "@/stores/settings";
import { useInbox } from "@/stores/inbox";
import { toast } from "@/stores/toasts";
import { useT, type TKey } from "@/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/input";
import { ConfirmDialog, Tip } from "@/components/ui/primitives";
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
        <p className="text-body-lg font-medium text-on-surface">{t("detail.loadFailed")}</p>
        {showBack && onBack ? (
          <Button variant="outlined" className="mt-4" onClick={onBack}>
            <ChevronLeft className="size-4" aria-hidden="true" /> {t("detail.backToInbox")}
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
    <article className="flex h-full min-w-0 flex-col overflow-hidden bg-surface md:rounded-2xl md:bg-surface-lowest">
      {/* Mobile full-screen navigation bar (replaces global TopBar + TabBar). */}
      {showBack && onBack ? (
        <div className="sticky top-0 z-20 flex min-h-14 items-center justify-between gap-2 border-b border-outline-variant/60 bg-surface-container px-2 pb-1.5 pt-[calc(env(safe-area-inset-top)+6px)] md:hidden">
          <button
            type="button"
            onClick={onBack}
            className="md-state-layer inline-flex min-h-10 items-center gap-0.5 rounded-full pl-1 pr-3 text-label-lg text-primary"
            aria-label={t("detail.backToInbox")}
          >
            <ChevronLeft className="size-5" aria-hidden="true" />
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

      <header className="border-b border-outline-variant/60 px-4 pb-3 pt-3.5 md:px-6 md:pt-5">
        <div className="flex items-start gap-2.5">
          <SourceAvatar source={message.source.name} className="mt-0.5 size-10 [&_svg]:size-5" />
          <div className="min-w-0 flex-1 pt-1">
            <div className="truncate text-title-md text-on-surface">{message.source.name}</div>
            <div className="whitespace-nowrap text-xs text-on-surface-variant">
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

        <h1 className="mt-3 text-title-lg font-medium leading-snug tracking-tight text-on-surface md:text-headline-sm">
          {message.title}
        </h1>

        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
          <Badge variant={priorityVariant}>{t(PRIORITY_KEY[message.priority])}</Badge>
          <Badge variant="normal">{channelName}</Badge>
          {(message.tags ?? []).map((tag) => (
            <button
              key={tag}
              type="button"
              onClick={() => useInbox.getState().setFilters({ tag })}
              className="rounded-full bg-primary-container/70 px-2 py-0.5 text-label-sm font-medium text-on-primary-container transition-colors hover:bg-primary-container"
            >
              #{tag}
            </button>
          ))}
          {isArchived && <Badge variant="neutral">{t("detail.archivedBadge")}</Badge>}
          <button
            type="button"
            onClick={() => {
              navigator.clipboard?.writeText(message.id).then(
                () => toast(t("toast.idCopied")),
                () => toast(t("toast.copyFailed"), { tone: "error" }),
              );
            }}
            className="md-state-layer ml-auto inline-flex min-h-8 items-center gap-1 rounded-full border border-outline-variant px-2.5 font-mono text-xs text-on-surface-variant"
            title={t("detail.copyIdTitle")}
            aria-label={t("detail.copyIdTitle")}
          >
            <Copy className="size-3" aria-hidden="true" />
            <span className="max-w-[110px] truncate sm:max-w-none">{message.id}</span>
          </button>
        </div>
      </header>

      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-contain px-4 py-4 md:px-6 md:pb-8">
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
    <div className="mt-6 border-t border-outline-variant/60 pt-4">
      <h2 className="text-label-md font-medium uppercase tracking-wide text-on-surface-variant">
        {t("detail.replies")} ({total})
      </h2>
      <ul className="mt-3 space-y-3">
        {pages.flatMap((page) => page.data).map((reply) => (
          <li key={reply.id} className="flex gap-2.5">
            <span
              className={cn(
                "mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-full",
                reply.author_kind === "agent"
                  ? "bg-tertiary-container text-on-tertiary-container"
                  : "bg-surface-high text-on-surface-variant",
              )}
              title={reply.author_kind === "agent" ? t("detail.replyAgent") : t("detail.replyUser")}
            >
              {reply.author_kind === "agent" ? (
                <Bot className="size-4" aria-hidden="true" />
              ) : (
                <User className="size-4" aria-hidden="true" />
              )}
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex items-baseline gap-2">
                <span className="truncate text-title-sm text-on-surface">{reply.author_label}</span>
                <span className="whitespace-nowrap text-xs text-on-surface-variant">
                  {formatDateTime(reply.created_at, timeFormat)}
                </span>
              </div>
              <p className="mt-0.5 whitespace-pre-wrap break-words text-body-md leading-relaxed text-on-surface-variant">
                {reply.body}
              </p>
            </div>
          </li>
        ))}
      </ul>
      {replies.hasNextPage && (
        <button
          type="button"
          onClick={() => void replies.fetchNextPage()}
          disabled={replies.isFetchingNextPage}
          className="md-state-layer mt-3 min-h-10 rounded-full px-3 text-label-lg text-primary disabled:opacity-38"
        >
          {t("detail.repliesMore")}
        </button>
      )}
    </div>
  );
}

/** Bottom-docked MD3 reply input; Enter sends (IME-safe), Shift+Enter inserts newline. */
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
    <div className="border-t border-outline-variant/60 bg-surface px-3 pt-2.5 pb-[calc(env(safe-area-inset-bottom)+10px)] focus-within:pb-2.5 md:bg-surface-lowest md:px-6 md:py-3">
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
          className="max-h-40 min-h-11 flex-1 resize-none rounded-[24px] border-transparent bg-surface-high px-4 py-2.5"
        />
        <Button
          variant="filled"
          size="icon"
          disabled={!draft.trim() || submit.isPending}
          onClick={send}
          className="size-10 shrink-0"
          aria-label={t("detail.replySend")}
        >
          <SendHorizontal className="size-5" aria-hidden="true" />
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
        {isUnread ? (
          <BellRing className="size-5" aria-hidden="true" />
        ) : (
          <BellOff className="size-5" aria-hidden="true" />
        )}
      </IconButton>
      <IconButton
        label={starred ? t("detail.unstar") : t("detail.star")}
        disabled={updatePending}
        onClick={onToggleStar}
        className={starred ? "text-warning" : undefined}
      >
        <Star className={cn("size-5", starred && "fill-warning")} aria-hidden="true" />
      </IconButton>
      <IconButton
        label={isArchived ? t("detail.unarchive") : t("detail.archive")}
        disabled={updatePending}
        onClick={onToggleArchive}
      >
        {isArchived ? (
          <ArchiveRestore className="size-5" aria-hidden="true" />
        ) : (
          <Archive className="size-5" aria-hidden="true" />
        )}
      </IconButton>
      <IconButton
        label={t("detail.delete")}
        disabled={removePending}
        onClick={onDelete}
        className="hover:text-error"
      >
        <Trash2 className="size-5" aria-hidden="true" />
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
    <Tip content={label}>
      <button
        type="button"
        onClick={onClick}
        disabled={disabled}
        aria-label={label}
        className={cn(
          "md-state-layer flex size-10 items-center justify-center rounded-full text-on-surface-variant transition-colors disabled:pointer-events-none disabled:opacity-38",
          className,
        )}
      >
        {children}
      </button>
    </Tip>
  );
}
