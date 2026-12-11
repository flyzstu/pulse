import { useState } from "react";
import { useNavigate } from "react-router";
import { MessagesSquare, Pencil, Tags, Trash2 } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { ConfirmDialog, Spinner } from "@/components/ui/primitives";
import { EmptyState } from "@/components/common/EmptyState";
import { useChannels, useDeleteChannel } from "@/api/hooks";
import { isPulseApiError } from "@/api/client";
import { useInbox } from "@/stores/inbox";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { timeAgo } from "@/utils";
import type { Channel, ChannelDetail, CreatedChannelToken } from "@/api/types";
import { ChannelForm } from "@/pages/channels/ChannelForm";
import { ChannelDetail as ChannelDetailPanel } from "@/pages/channels/ChannelDetail";

export function ChannelsPage() {
  const t = useT();
  const navigate = useNavigate();
  const channels = useChannels();
  const deleteChannel = useDeleteChannel();

  const [creating, setCreating] = useState(false);
  const [detailId, setDetailId] = useState<string | null>(null);
  const [editing, setEditing] = useState<Channel | null>(null);
  const [deleting, setDeleting] = useState<Channel | null>(null);
  const [createdToken, setCreatedToken] = useState<CreatedChannelToken | null>(null);

  const viewMessages = (slug: string) => {
    useInbox.getState().setFilters({ channel: slug });
    void navigate("/inbox");
  };

  return (
    <PageBody>
      <PageHeader
        title={t("ch.title")}
        description={t("ch.subtitle")}
        action={
          <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
            {t("ch.add")}
          </Button>
        }
      />

      {channels.isLoading ? (
        <div className="mt-6 flex justify-center">
          <Spinner />
        </div>
      ) : channels.isError ? (
        <EmptyState icon={<Tags />} title={t("list.loadFailed")} />
      ) : (channels.data ?? []).length === 0 ? (
        <EmptyState icon={<Tags />} title={t("ch.none")} description={t("ch.noneDesc")} />
      ) : (
        <div className="mt-4 overflow-hidden rounded-2xl border border-line/80 bg-surface shadow-card">
          <ul className="divide-y divide-line/80">
            {(channels.data ?? []).map((channel) => (
              <li key={channel.id} className="px-4 py-3.5 transition-colors hover:bg-hover/60">
                <div className="flex items-start gap-3">
                  <span className="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-xl bg-brand-soft text-sm font-bold text-brand">
                    #
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="truncate text-base font-semibold text-ink">{channel.name}</span>
                      <Badge variant={channel.push_enabled ? "success" : "neutral"}>
                        {channel.push_enabled ? t("ch.pushOn") : t("ch.pushOff")}
                      </Badge>
                      <span className="ml-auto shrink-0 text-xs tabular-nums text-ink-tertiary">
                        {timeAgo(channel.created_at)}
                      </span>
                    </div>
                    <p className="mt-0.5 truncate text-xs text-ink-tertiary">
                      {channel.slug} · {t("ch.tokenCount", { n: channel.token_count ?? 0 })} ·{" "}
                      {t("ch.destCount", { n: channel.destination_count ?? 0 })} ·{" "}
                      {channel.push_scope === "all" ? t("ch.pushScopeAll") : t("ch.pushScopeSelected")}
                    </p>
                    {channel.description && (
                      <p className="mt-1 text-sm text-ink-secondary">{channel.description}</p>
                    )}
                    <div className="mt-2.5 flex flex-wrap items-center gap-1">
                      <Button variant="ghost" size="sm" onClick={() => setDetailId(channel.id)}>
                        <Pencil className="size-3.5" /> {t("common.manage")}
                      </Button>
                      <Button variant="ghost" size="sm" onClick={() => viewMessages(channel.slug)}>
                        <MessagesSquare className="size-3.5" /> {t("ch.viewMessages")}
                      </Button>
                      <Button variant="ghost" size="sm" onClick={() => setEditing(channel)}>
                        {t("common.edit")}
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="ml-auto hover:text-danger"
                        onClick={() => setDeleting(channel)}
                        aria-label={t("ch.deleteConfirm")}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        </div>
      )}

      <ChannelForm
        key={creating ? "channel-create" : "channel-create-idle"}
        open={creating}
        onOpenChange={setCreating}
        onCreated={(detail: ChannelDetail) => {
          setCreating(false);
          setDetailId(detail.channel.id);
          if (detail.token) setCreatedToken(detail.token);
        }}
      />

      <ChannelForm
        key={editing?.id ?? "channel-edit"}
        open={Boolean(editing)}
        channel={editing}
        onOpenChange={(open) => !open && setEditing(null)}
        onCreated={() => setEditing(null)}
      />

      <ChannelDetailPanel
        key={detailId ?? "channel-detail-idle"}
        channelId={detailId}
        open={Boolean(detailId)}
        initialToken={createdToken}
        onOpenChange={(open) => {
          if (!open) {
            setDetailId(null);
            setCreatedToken(null);
          }
        }}
      />

      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(v) => (v ? undefined : setDeleting(null))}
        title={t("ch.deleteTitle", { n: deleting?.name ?? "" })}
        description={t("ch.deleteDesc")}
        confirmLabel={t("ch.deleteConfirm")}
        destructive
        onConfirm={() => {
          if (!deleting) return;
          const target = deleting;
          deleteChannel.mutate(target.id, {
            onSuccess: () => {
              toast(t("toast.chDeleted", { n: target.name }));
              setDeleting(null);
            },
            onError: (err) =>
              toast(
                isPulseApiError(err) && err.code === "channel_in_use" ? t("toast.chDeleteConflict") : err.message,
                { tone: "error" },
              ),
          });
        }}
      />
    </PageBody>
  );
}
