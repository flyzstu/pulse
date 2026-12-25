import { useState } from "react";
import { Copy, KeyRound, Pencil, Plus, RefreshCw, Send, Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Modal, SectionCard, Spinner } from "@/components/ui/primitives";
import { Field, Input } from "@/components/ui/input";
import {
  useChannel,
  useChannelDestinations,
  useChannelTokens,
  useCreateChannelToken,
  useDeleteDestination,
  useDevices,
  useRevokeChannelToken,
  useRotateChannelToken,
  useTestDestination,
} from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import type { Channel, ChannelDestination, ChannelToken, CreatedChannelToken } from "@/api/types";
import {
  DestinationForm,
  draftFromDestination,
  emptyDestination,
  type DestinationDraft,
} from "@/pages/channels/DestinationForm";
import { ChannelForm } from "@/pages/channels/ChannelForm";

export function ChannelDetail({
  channelId,
  open,
  initialToken,
  onOpenChange,
}: {
  channelId: string | null;
  open: boolean;
  initialToken?: CreatedChannelToken | null;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useT();
  const detail = useChannel(channelId);
  const tokens = useChannelTokens(channelId);
  const destinations = useChannelDestinations(channelId);
  const devices = useDevices().data ?? [];
  const createToken = useCreateChannelToken();
  const revokeToken = useRevokeChannelToken();
  const rotateToken = useRotateChannelToken();
  const deleteDestination = useDeleteDestination();
  const testDestination = useTestDestination();

  const [tokenLabel, setTokenLabel] = useState("");
  const [revealed, setRevealed] = useState<CreatedChannelToken | null>(initialToken ?? null);
  const [tokenAction, setTokenAction] = useState<{ kind: "revoke" | "rotate"; token: ChannelToken } | null>(null);
  const [destDraft, setDestDraft] = useState<DestinationDraft | null>(null);
  const [deletingDestination, setDeletingDestination] = useState<ChannelDestination | null>(null);
  const [editingChannel, setEditingChannel] = useState(false);
  const [testingId, setTestingId] = useState<string | null>(null);

  const channel = detail.data?.channel;
  const pushDeviceNames = (channel?.push_device_ids ?? [])
    .map((id) => devices.find((d) => d.id === id)?.name ?? id)
    .filter(Boolean);

  const issueToken = () => {
    if (!channelId) return;
    createToken.mutate(
      { channelId, input: { label: tokenLabel.trim() || undefined } },
      {
        onSuccess: (created) => {
          setRevealed(created);
          setTokenLabel("");
          toast(t("toast.tokenCreated"));
        },
        onError: (err) => toast(err.message, { tone: "error" }),
      },
    );
  };

  const confirmTokenAction = () => {
    if (!channelId || !tokenAction) return;
    if (tokenAction.kind === "rotate") {
      rotateToken.mutate(
        { channelId, tokenId: tokenAction.token.id },
        {
          onSuccess: (created) => {
            setRevealed(created);
            toast(t("toast.tokenRotated"));
            setTokenAction(null);
          },
          onError: (err) => toast(err.message, { tone: "error" }),
        },
      );
    } else {
      revokeToken.mutate(
        { channelId, tokenId: tokenAction.token.id },
        {
          onSuccess: () => {
            toast(t("toast.tokenRevoked"));
            setTokenAction(null);
          },
          onError: (err) => toast(err.message, { tone: "error" }),
        },
      );
    }
  };

  return (
    <>
      <Modal
        open={open}
        onOpenChange={(next) => {
          if (!next) {
            setEditingChannel(false);
            setDestDraft(null);
          }
          onOpenChange(next);
        }}
        title={channel ? `${channel.name} · ${channel.slug}` : t("ch.detailTitle")}
      >
        {detail.isLoading || !channel ? (
          <div className="flex items-center justify-center py-10">
            <Spinner />
          </div>
        ) : (
          <div className="max-h-[75vh] space-y-4 overflow-y-auto pr-1">
            <div className="flex flex-wrap items-center gap-2">
              {channel.description && (
                <p className="w-full text-body-md text-on-surface-variant">{channel.description}</p>
              )}
              <Badge variant={channel.push_enabled ? "success" : "neutral"}>
                {channel.push_enabled ? t("ch.pushOn") : t("ch.pushOff")}
              </Badge>
              <Badge>{channel.push_scope === "all" ? t("ch.pushScopeAll") : t("ch.pushScopeSelected")}</Badge>
              <Button variant="text" size="sm" onClick={() => setEditingChannel(true)}>
                <Pencil className="size-4" aria-hidden="true" /> {t("common.edit")}
              </Button>
            </div>

            <SectionCard
              title={t("ch.destinations")}
              action={
                <Button variant="tonal" size="sm" onClick={() => setDestDraft(emptyDestination("bark"))}>
                  <Plus className="size-4" aria-hidden="true" /> {t("common.add")}
                </Button>
              }
            >
              {destinations.isLoading ? (
                <Spinner />
              ) : (destinations.data ?? []).length === 0 ? (
                <p className="py-2 text-body-md text-on-surface-variant">{t("ch.destinationsEmpty")}</p>
              ) : (
                <ul className="divide-y divide-outline-variant/60">
                  {(destinations.data ?? []).map((destination) => (
                    <li key={destination.id} className="flex flex-wrap items-center gap-2 py-2.5">
                      <Badge variant={destination.enabled ? "brand" : "neutral"}>
                        {t(`dest.type.${destination.type}` as never)}
                      </Badge>
                      <span className="min-w-0 flex-1 truncate text-title-sm text-on-surface">
                        {destination.name}
                      </span>
                      <span className="text-label-md text-on-surface-variant">
                        {t("ch.destMinPriorityShort", { p: t(`priority.${destination.min_priority}` as never) })}
                      </span>
                      <Button
                        variant="text"
                        size="icon"
                        disabled={testingId === destination.id}
                        aria-label={t("dev.test")}
                        onClick={() => {
                          if (!channelId) return;
                          setTestingId(destination.id);
                          testDestination.mutate(
                            { channelId, destinationId: destination.id },
                            {
                              onSuccess: () => toast(t("toast.destTestOk")),
                              onError: (err) => toast(err.message, { tone: "error" }),
                              onSettled: () => setTestingId(null),
                            },
                          );
                        }}
                      >
                        <Send className="size-4" aria-hidden="true" />
                      </Button>
                      <Button
                        variant="text"
                        size="icon"
                        aria-label={t("common.edit")}
                        onClick={() => setDestDraft(draftFromDestination(destination))}
                      >
                        <Pencil className="size-4" aria-hidden="true" />
                      </Button>
                      <Button
                        variant="text"
                        size="icon"
                        className="text-error"
                        aria-label={t("common.delete")}
                        onClick={() => setDeletingDestination(destination)}
                      >
                        <Trash2 className="size-4" aria-hidden="true" />
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </SectionCard>

            <SectionCard title={t("ch.push")}>
              <div className="space-y-2 text-body-md text-on-surface-variant">
                <div className="flex items-center gap-2">
                  <span>{t("ch.pushEnabled")}</span>
                  <Badge variant={channel.push_enabled ? "success" : "neutral"}>
                    {channel.push_enabled ? t("common.on") : t("common.off")}
                  </Badge>
                </div>
                <div>
                  {t("ch.pushDevices")}:{" "}
                  {channel.push_scope === "all"
                    ? t("ch.pushScopeAll")
                    : pushDeviceNames.length
                      ? pushDeviceNames.join(", ")
                      : t("ch.pushNoDevices")}
                </div>
              </div>
            </SectionCard>

            <SectionCard title={t("ch.tokens")}>
              <div className="space-y-3">
                <div className="flex flex-wrap items-end gap-2">
                  <Field label={t("ch.tokenLabel")} hint={t("ch.tokenLabelHint")}>
                    <Input
                      value={tokenLabel}
                      onChange={(e) => setTokenLabel(e.target.value)}
                      placeholder={t("ch.tokenLabelPh")}
                    />
                  </Field>
                  <Button variant="filled" size="sm" onClick={issueToken} disabled={createToken.isPending}>
                    <KeyRound className="size-4" aria-hidden="true" /> {t("ch.addToken")}
                  </Button>
                </div>
                {tokens.isLoading ? (
                  <Spinner />
                ) : (tokens.data ?? []).length === 0 ? (
                  <p className="text-body-md text-on-surface-variant">{t("ch.tokensEmpty")}</p>
                ) : (
                  <ul className="divide-y divide-outline-variant/60">
                    {(tokens.data ?? []).map((token) => (
                      <li key={token.id} className="flex flex-wrap items-center gap-2 py-2.5">
                        <span className="min-w-0 flex-1 truncate text-title-sm text-on-surface">
                          {token.label}
                        </span>
                        <code className="rounded-md bg-surface-highest px-1.5 py-0.5 font-mono text-label-md text-on-surface-variant">
                          {token.key_prefix}…
                        </code>
                        {token.revoked_at ? (
                          <Badge variant="neutral">{t("ch.tokenRevoked")}</Badge>
                        ) : (
                          <>
                            <span className="text-label-md text-on-surface-variant">
                              {token.last_used_at
                                ? t("ch.tokenLastUsed", { s: new Date(token.last_used_at).toLocaleDateString() })
                                : t("ch.tokenNeverUsed")}
                            </span>
                            <Button
                              variant="text"
                              size="icon"
                              aria-label={t("ch.tokenRotateTitle")}
                              onClick={() => setTokenAction({ kind: "rotate", token })}
                            >
                              <RefreshCw className="size-4" aria-hidden="true" />
                            </Button>
                            <Button
                              variant="text"
                              size="icon"
                              className="text-error"
                              aria-label={t("ch.tokenRevokeTitle")}
                              onClick={() => setTokenAction({ kind: "revoke", token })}
                            >
                              <Trash2 className="size-4" aria-hidden="true" />
                            </Button>
                          </>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </SectionCard>
          </div>
        )}
      </Modal>

      <ConfirmDialog
        open={!!tokenAction}
        onOpenChange={(v) => (v ? undefined : setTokenAction(null))}
        title={tokenAction?.kind === "rotate" ? t("ch.tokenRotateTitle") : t("ch.tokenRevokeTitle")}
        description={tokenAction?.kind === "rotate" ? t("ch.tokenRotateDesc") : t("ch.tokenRevokeDesc")}
        confirmLabel={t("common.confirm")}
        destructive={tokenAction?.kind === "revoke"}
        onConfirm={confirmTokenAction}
      />

      <ConfirmDialog
        open={!!deletingDestination}
        onOpenChange={(v) => (v ? undefined : setDeletingDestination(null))}
        title={t("ch.destDeleteTitle")}
        description={t("ch.destDeleteDesc", { n: deletingDestination?.name ?? "" })}
        confirmLabel={t("common.delete")}
        destructive
        onConfirm={() => {
          if (!channelId || !deletingDestination) return;
          deleteDestination.mutate(
            { channelId, destinationId: deletingDestination.id },
            {
              onSuccess: () => {
                toast(t("toast.destDeleted"));
                setDeletingDestination(null);
              },
              onError: (err) => toast(err.message, { tone: "error" }),
            },
          );
        }}
      />

      {channelId && destDraft && (
        <DestinationForm
          key={destDraft.id ?? `${destDraft.type}-new`}
          channelId={channelId}
          draft={destDraft}
          open={!!destDraft}
          onOpenChange={(v) => !v && setDestDraft(null)}
          onSaved={() => setDestDraft(null)}
        />
      )}

      {channel && (
        <ChannelForm
          open={editingChannel}
          channel={channel}
          onOpenChange={setEditingChannel}
          onCreated={() => setEditingChannel(false)}
        />
      )}

      <TokenReveal token={revealed} onClose={() => setRevealed(null)} />
    </>
  );
}

function TokenReveal({ token, onClose }: { token: CreatedChannelToken | null; onClose: () => void }) {
  const t = useT();
  return (
    <Modal open={!!token} onOpenChange={(v) => (v ? undefined : onClose())} title={t("ch.tokenKeyOnce")}>
      <div className="space-y-3">
        <p className="text-body-md text-on-surface-variant">{t("ch.tokenKeyOnceDesc")}</p>
        <div className="flex items-center gap-2 rounded-xl bg-surface-highest p-3">
          <code className="min-w-0 flex-1 break-all font-mono text-body-md text-on-surface">{token?.key}</code>
          <Button
            variant="tonal"
            size="icon"
            aria-label={t("common.copy")}
            onClick={() => {
              if (!token) return;
              void navigator.clipboard?.writeText(token.key);
              toast(t("common.copied"));
            }}
          >
            <Copy className="size-4" aria-hidden="true" />
          </Button>
        </div>
        <div className="flex justify-end">
          <Button variant="filled" onClick={onClose}>
            {t("common.close")}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

export type { Channel };
