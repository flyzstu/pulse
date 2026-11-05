import { useState } from "react";
import { useNavigate } from "react-router";
import { Inbox, Pencil, Plus, Tags, Trash2 } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Field, Input, Textarea } from "@/components/ui/input";
import { ConfirmDialog, Modal } from "@/components/ui/primitives";
import { EmptyState } from "@/components/common/EmptyState";
import { useChannels, useCreateChannel, useDeleteChannel, useUpdateChannel } from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useInbox } from "@/stores/inbox";
import { useT } from "@/i18n";
import { isPulseApiError } from "@/api/client";
import { timeAgo } from "@/utils";
import type { Channel } from "@/api/types";

const SLUG_PATTERN = /^[a-z0-9][a-z0-9_-]{0,63}$/;

export function ChannelsPage() {
  const t = useT();
  const navigate = useNavigate();
  const channels = useChannels();
  const deleteChannel = useDeleteChannel();
  const [editorOpen, setEditorOpen] = useState(false);
  const [editing, setEditing] = useState<Channel | null>(null);
  const [deleting, setDeleting] = useState<Channel | null>(null);

  return (
    <PageBody>
      <PageHeader
        title={t("ch.title")}
        description={t("ch.subtitle")}
        action={
          <Button
            variant="primary"
            size="sm"
            onClick={() => {
              setEditing(null);
              setEditorOpen(true);
            }}
          >
            <Plus className="size-3.5" /> {t("ch.add")}
          </Button>
        }
      />

      <div className="mt-4 space-y-2.5">
        {channels.isLoading ? (
          <p className="py-8 text-center text-[13px] text-ink-tertiary">{t("list.loadingMore")}</p>
        ) : channels.isError ? (
          <EmptyState icon={<Tags />} title={t("list.loadFailed")} />
        ) : (channels.data ?? []).length === 0 ? (
          <EmptyState
            icon={<Tags />}
            title={t("ch.none")}
            description={t("ch.noneDesc")}
            action={
              <Button
                variant="primary"
                size="sm"
                onClick={() => {
                  setEditing(null);
                  setEditorOpen(true);
                }}
              >
                <Plus className="size-3.5" /> {t("ch.add")}
              </Button>
            }
          />
        ) : (
          (channels.data ?? []).map((channel) => (
            <div key={channel.id} className="rounded-xl border border-line bg-surface p-4 shadow-card">
              <div className="flex items-start gap-3">
                <span className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-brand-soft-line bg-brand-soft text-brand">
                  <Tags className="size-4" />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[14px] font-semibold text-ink">{channel.name}</span>
                    <Badge className="font-mono">{channel.slug}</Badge>
                  </div>
                  {channel.description ? (
                    <p className="mt-1 text-[12.5px] text-ink-secondary">{channel.description}</p>
                  ) : null}
                  <p className="mt-1 text-[12px] text-ink-tertiary">{t("src.added", { s: timeAgo(channel.created_at) })}</p>
                </div>
              </div>
              <div className="mt-3 flex items-center justify-end gap-1.5">
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    useInbox.getState().setFilters({ channel: channel.slug });
                    navigate("/inbox");
                  }}
                >
                  <Inbox className="size-3.5" /> {t("ch.viewMessages")}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setEditing(channel);
                    setEditorOpen(true);
                  }}
                >
                  <Pencil className="size-3.5" /> {t("common.edit")}
                </Button>
                <Button variant="ghost" size="sm" className="hover:text-danger" onClick={() => setDeleting(channel)}>
                  <Trash2 className="size-3.5" /> {t("common.delete")}
                </Button>
              </div>
            </div>
          ))
        )}
      </div>

      <ChannelEditor key={editing?.id ?? "new"} open={editorOpen} onOpenChange={setEditorOpen} channel={editing} />

      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(v) => (v ? undefined : setDeleting(null))}
        title={t("ch.deleteTitle", { n: deleting?.name ?? "" })}
        description={t("ch.deleteDesc")}
        confirmLabel={t("ch.deleteConfirm")}
        destructive
        onConfirm={() => {
          if (!deleting) return;
          deleteChannel.mutate(deleting.id, {
            onSuccess: () => toast(t("toast.chDeleted", { n: deleting.name })),
            onError: (e) => {
              if (isPulseApiError(e) && e.status === 409) toast(t("toast.chDeleteConflict"), { tone: "error" });
              else toast(t("toast.actionFailed"), { tone: "error" });
            },
          });
        }}
      />
    </PageBody>
  );
}

/* --------------------------------- editor --------------------------------- */

function ChannelEditor({
  open,
  onOpenChange,
  channel,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  channel: Channel | null;
}) {
  const t = useT();
  const createChannel = useCreateChannel();
  const updateChannel = useUpdateChannel();
  const [name, setName] = useState(channel?.name ?? "");
  const [slug, setSlug] = useState(channel?.slug ?? "");
  const [description, setDescription] = useState(channel?.description ?? "");

  const slugValid = SLUG_PATTERN.test(slug);
  const valid = name.trim().length > 0 && (channel ? true : slugValid);

  const submit = () => {
    if (channel) {
      updateChannel.mutate(
        { id: channel.id, input: { name: name.trim(), description: description.trim() || undefined } },
        {
          onSuccess: () => {
            toast(t("toast.chUpdated", { n: name.trim() }));
            onOpenChange(false);
          },
          onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
        },
      );
    } else {
      createChannel.mutate(
        { slug: slug.trim(), name: name.trim(), description: description.trim() || undefined },
        {
          onSuccess: (created) => {
            toast(t("toast.chCreated", { n: created.name }));
            onOpenChange(false);
          },
          onError: (e) => {
            if (isPulseApiError(e) && e.status === 409) toast(t("toast.chSlugConflict"), { tone: "error" });
            else toast(t("toast.actionFailed"), { tone: "error" });
          },
        },
      );
    }
  };

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title={channel ? t("ch.editTitle") : t("ch.addTitle")}
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (valid) submit();
        }}
      >
        <Field label={t("ch.nameLabel")} htmlFor="ch-name">
          <Input id="ch-name" value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} />
        </Field>

        {!channel && (
          <Field label={t("ch.slugLabel")} htmlFor="ch-slug" hint={t("ch.slugHint")}>
            <Input
              id="ch-slug"
              value={slug}
              onChange={(e) => setSlug(e.target.value.toLowerCase())}
              required
              maxLength={64}
              className="font-mono"
              aria-invalid={slug.length > 0 && !slugValid}
            />
          </Field>
        )}
        {channel && (
          <Field label={t("ch.slugLabel")}>
            <code className="block rounded-md border border-line bg-surface-muted px-2.5 py-1.5 font-mono text-[12px] text-ink-secondary">
              {channel.slug}
            </code>
          </Field>
        )}

        <Field label={t("ch.descLabel")} htmlFor="ch-desc">
          <Textarea
            id="ch-desc"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            maxLength={500}
          />
        </Field>

        <div className="flex justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" type="submit" disabled={!valid || createChannel.isPending || updateChannel.isPending}>
            {channel ? t("common.save") : t("ch.add")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
