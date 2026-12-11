import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { Modal, SectionCard, SwitchRow } from "@/components/ui/primitives";
import { Button } from "@/components/ui/button";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { useCreateChannel, useDevices, useUpdateChannel } from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import type { Channel, ChannelDetail, CreateChannelRequest } from "@/api/types";
import {
  DestinationEditor,
  draftToInput,
  emptyDestination,
  type DestinationDraft,
  type DestinationType,
} from "@/pages/channels/DestinationForm";

const SLUG_PATTERN = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const ADD_TYPES: DestinationType[] = ["bark", "ntfy", "webhook"];

interface DraftWithKey extends DestinationDraft {
  key: string;
}

export function ChannelForm({
  open,
  channel,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  channel?: Channel | null;
  onOpenChange: (open: boolean) => void;
  onCreated?: (detail: ChannelDetail) => void;
}) {
  const t = useT();
  const devices = useDevices().data ?? [];
  const createChannel = useCreateChannel();
  const updateChannel = useUpdateChannel();
  const editing = Boolean(channel);

  const [slug, setSlug] = useState(channel?.slug ?? "");
  const [name, setName] = useState(channel?.name ?? "");
  const [description, setDescription] = useState(channel?.description ?? "");
  const [pushEnabled, setPushEnabled] = useState(channel?.push_enabled ?? true);
  const [pushScope, setPushScope] = useState<"all" | "selected">(channel?.push_scope ?? "all");
  const [deviceIds, setDeviceIds] = useState<string[]>(channel?.push_device_ids ?? []);
  const [destinations, setDestinations] = useState<DraftWithKey[]>([]);
  const [issueToken, setIssueToken] = useState(true);
  const [tokenLabel, setTokenLabel] = useState("");
  const [error, setError] = useState<string | null>(null);

  const addDestination = (type: DestinationType) => {
    setDestinations((prev) => [
      ...prev,
      { ...emptyDestination(type), key: crypto.randomUUID() },
    ]);
  };

  const toggleDevice = (id: string) => {
    setDeviceIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!name.trim()) {
      setError(t("ch.nameRequired"));
      return;
    }
    if (!editing && !SLUG_PATTERN.test(slug)) {
      setError(t("ch.slugInvalid"));
      return;
    }
    if (pushScope === "selected" && deviceIds.length === 0) {
      setError(t("ch.pushNoDevices"));
      return;
    }

    if (editing && channel) {
      updateChannel.mutate(
        {
          id: channel.id,
          input: {
            name: name.trim(),
            description: description.trim() || undefined,
            push_enabled: pushEnabled,
            push_scope: pushScope,
            push_device_ids: pushScope === "selected" ? deviceIds : [],
          },
        },
        {
          onSuccess: (detail) => {
            toast(t("toast.chUpdated", { n: detail.channel.name }));
            onCreated?.(detail);
            onOpenChange(false);
          },
          onError: (err) => setError(err.message),
        },
      );
      return;
    }

    let inputs;
    try {
      inputs = destinations.map(draftToInput);
    } catch {
      setError(t("toast.invalidHeaders"));
      return;
    }
    const payload: CreateChannelRequest = {
      slug,
      name: name.trim(),
      description: description.trim() || undefined,
      push_enabled: pushEnabled,
      push_scope: pushScope,
      push_device_ids: pushScope === "selected" ? deviceIds : [],
      destinations: inputs,
      issue_token: issueToken ? { label: tokenLabel.trim() || undefined } : undefined,
    };
    createChannel.mutate(payload, {
      onSuccess: (detail) => {
        toast(t("toast.chCreated", { n: detail.channel.name }));
        onCreated?.(detail);
        onOpenChange(false);
      },
      onError: (err) => setError(err.message),
    });
  };

  const pending = createChannel.isPending || updateChannel.isPending;

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title={editing ? t("ch.editTitle") : t("ch.addTitle")}
    >
      <form onSubmit={submit} className="max-h-[75vh] space-y-4 overflow-y-auto pr-1">
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t("ch.nameLabel")}>
            <Input value={name} onChange={(e) => setName(e.target.value)} required />
          </Field>
          <Field label={t("ch.slugLabel")} hint={editing ? t("ch.slugLocked") : t("ch.slugHint")}>
            <Input
              value={slug}
              onChange={(e) => setSlug(e.target.value.toLowerCase())}
              pattern="^[a-z0-9][a-z0-9_-]{0,63}$"
              disabled={editing}
              required
            />
          </Field>
        </div>
        <Field label={t("ch.descLabel")}>
          <Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>

        <SectionCard title={t("ch.push")}>
          <div className="space-y-3">
            <SwitchRow
              label={t("ch.pushEnabled")}
              checked={pushEnabled}
              onCheckedChange={setPushEnabled}
            />
            <Field label={t("ch.pushScope")}>
              <Select
                value={pushScope}
                onChange={(e) => setPushScope(e.target.value as "all" | "selected")}
                disabled={!pushEnabled}
              >
                <option value="all">{t("ch.pushScopeAll")}</option>
                <option value="selected">{t("ch.pushScopeSelected")}</option>
              </Select>
            </Field>
            {pushScope === "selected" && (
              <div className="space-y-1.5">
                <div className="text-sm text-ink-secondary">{t("ch.pushDevices")}</div>
                {devices.length === 0 ? (
                  <p className="text-sm text-ink-tertiary">{t("ch.pushNoDevicesRegistered")}</p>
                ) : (
                  <div className="grid gap-1.5 sm:grid-cols-2">
                    {devices.map((device) => (
                      <label
                        key={device.id}
                        className="flex cursor-pointer items-center gap-2 rounded-md border border-line px-2.5 py-2 text-sm hover:bg-surface-muted"
                      >
                        <input
                          type="checkbox"
                          checked={deviceIds.includes(device.id)}
                          onChange={() => toggleDevice(device.id)}
                        />
                        <span className="min-w-0 flex-1 truncate">{device.name}</span>
                        <code className="text-xs text-ink-tertiary">{device.identifier}</code>
                      </label>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </SectionCard>

        {!editing && (
          <SectionCard
            title={t("ch.destinations")}
            action={
              <div className="flex gap-1">
                {ADD_TYPES.map((type) => (
                  <Button
                    key={type}
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => addDestination(type)}
                  >
                    <Plus className="size-3.5" /> {t(`dest.type.${type}` as never)}
                  </Button>
                ))}
              </div>
            }
          >
            {destinations.length === 0 ? (
              <p className="py-2 text-sm text-ink-tertiary">{t("ch.destinationsEmpty")}</p>
            ) : (
              <div className="space-y-4">
                {destinations.map((draft, index) => (
                  <div key={draft.key} className="rounded-lg border border-line p-3">
                    <div className="mb-2 flex items-center justify-between">
                      <span className="text-sm font-medium text-ink-secondary">
                        {t(`dest.type.${draft.type}` as never)}
                      </span>
                      <Button
                        type="button"
                        variant="ghost"
                        size="iconSm"
                        className="hover:text-danger"
                        onClick={() => setDestinations((prev) => prev.filter((_, i) => i !== index))}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                    <DestinationEditor
                      draft={draft}
                      onChange={(next) =>
                        setDestinations((prev) =>
                          prev.map((item, i) => (i === index ? { ...next, key: item.key } : item)),
                        )
                      }
                    />
                  </div>
                ))}
              </div>
            )}
          </SectionCard>
        )}

        {!editing && (
          <SectionCard title={t("ch.tokens")}>
            <div className="space-y-3">
              <SwitchRow
                label={t("ch.issueToken")}
                checked={issueToken}
                onCheckedChange={setIssueToken}
              />
              {issueToken && (
                <Field label={t("ch.tokenLabel")} hint={t("ch.tokenLabelHint")}>
                  <Input
                    value={tokenLabel}
                    onChange={(e) => setTokenLabel(e.target.value)}
                    placeholder={t("ch.tokenLabelPh")}
                  />
                </Field>
              )}
            </div>
          </SectionCard>
        )}

        {error && <p className="text-sm text-danger">{error}</p>}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="subtle" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="primary" disabled={pending}>
            {t("common.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
