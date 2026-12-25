import { useState } from "react";
import { useNavigate } from "react-router";
import { MessagesSquare, Pencil, Plus, Tags, Trash2 } from "lucide-react";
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
          <Button
            variant="filled"
            size="sm"
            className="hidden md:inline-flex"
            onClick={() => setCreating(true)}
          >
            <Plus className="size-4" aria-hidden="true" /> {t("ch.add")}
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
        <div className="mt-4 space-y-3">
          {(channels.data ?? []).map((channel) => (
            <article key={channel.id} className="rounded-2xl bg-surface-low p-4">
              <div className="flex items-start gap-3">
                <span
                  className="flex size-10 shrink-0 items-center justify-center rounded-full bg-primary-container text-title-md text-on-primary-container"
                  aria-hidden="true"
                >
                  #
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate text-title-md text-on-surface">{channel.name}</span>
                    <Badge variant={channel.push_enabled ? "success" : "neutral"}>
                      {channel.push_enabled ? t("ch.pushOn") : t("ch.pushOff")}
                    </Badge>
                    <span className="ml-auto shrink-0 text-label-md tabular-nums text-on-surface-variant">
                      {timeAgo(channel.created_at)}
                    </span>
                  </div>
                  <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-label-md text-on-surface-variant">
                    <Badge variant="neutral">{channel.slug}</Badge>
                    <Badge variant="neutral">{t("ch.tokenCount", { n: channel.token_count ?? 0 })}</Badge>
                    <Badge variant="neutral">
                      {t("ch.destCount", { n: channel.destination_count ?? 0 })}
                    </Badge>
                    <Badge variant="neutral">
                      {channel.push_scope === "all" ? t("ch.pushScopeAll") : t("ch.pushScopeSelected")}
                    </Badge>
                  </div>
                  {channel.description && (
                    <p className="mt-1.5 text-body-md text-on-surface-variant">{channel.description}</p>
                  )}
                  <div className="mt-3 flex flex-wrap items-center gap-1">
                    <Button variant="tonal" size="sm" onClick={() => setDetailId(channel.id)}>
                      <Pencil className="size-3.5" aria-hidden="true" /> {t("common.manage")}
                    </Button>
                    <Button variant="text" size="sm" onClick={() => viewMessages(channel.slug)}>
                      <MessagesSquare className="size-3.5" aria-hidden="true" /> {t("ch.viewMessages")}
                    </Button>
                    <Button variant="text" size="sm" onClick={() => setEditing(channel)}>
                      {t("common.edit")}
                    </Button>
                    <Button
                      variant="text"
                      size="icon"
                      className="ml-auto text-error"
                      onClick={() => setDeleting(channel)}
                      aria-label={t("ch.deleteConfirm")}
                    >
                      <Trash2 className="size-4" aria-hidden="true" />
                    </Button>
                  </div>
                </div>
              </div>
            </article>
          ))}
        </div>
      )}

      <div className="h-16 md:hidden" aria-hidden="true" />

      <Button
        variant="fab"
        size="fab"
        className="fixed bottom-[calc(76px+env(safe-area-inset-bottom))] right-4 z-20 md:hidden"
        onClick={() => setCreating(true)}
      >
        <Plus className="size-5" aria-hidden="true" /> {t("ch.add")}
      </Button>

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
