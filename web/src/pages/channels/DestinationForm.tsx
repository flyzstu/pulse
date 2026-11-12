import { useState } from "react";
import { Modal } from "@/components/ui/primitives";
import { Button } from "@/components/ui/button";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { SwitchRow } from "@/components/ui/primitives";
import { useCreateDestination, useUpdateDestination } from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import type {
  ChannelDestination,
  CreateChannelDestinationRequest,
  Priority,
} from "@/api/types";

export type DestinationType = "bark" | "ntfy" | "webhook";
const TYPES: DestinationType[] = ["bark", "ntfy", "webhook"];
const PRIORITIES: Priority[] = ["low", "normal", "high", "critical"];

export interface DestinationDraft {
  id?: string;
  type: DestinationType;
  name: string;
  enabled: boolean;
  min_priority: Priority;
  config: Record<string, unknown>;
  headersText: string;
}

export function emptyDestination(type: DestinationType = "bark"): DestinationDraft {
  return {
    type,
    name: "",
    enabled: true,
    min_priority: "low",
    config: {},
    headersText: "",
  };
}

export function draftFromDestination(destination: ChannelDestination): DestinationDraft {
  return {
    id: destination.id,
    type: destination.type as DestinationType,
    name: destination.name,
    enabled: destination.enabled,
    min_priority: destination.min_priority,
    config: { ...(destination.config ?? {}) },
    headersText: destination.config?.headers ? JSON.stringify(destination.config.headers, null, 2) : "",
  };
}

function stringValue(config: Record<string, unknown>, key: string): string {
  const value = config[key];
  return typeof value === "string" ? value : "";
}

export function draftToInput(draft: DestinationDraft): CreateChannelDestinationRequest {
  const config: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(draft.config)) {
    if (typeof value === "string") {
      if (value.trim() !== "") config[key] = value.trim();
    } else if (value !== undefined && value !== null) {
      config[key] = value;
    }
  }
  if (draft.type === "webhook" && draft.headersText.trim()) {
    config.headers = JSON.parse(draft.headersText);
  }
  return {
    name: draft.name.trim() || draft.type,
    type: draft.type,
    enabled: draft.enabled,
    min_priority: draft.min_priority,
    config,
  };
}

export function DestinationEditor({
  draft,
  onChange,
  writable = true,
}: {
  draft: DestinationDraft;
  onChange: (next: DestinationDraft) => void;
  writable?: boolean;
}) {
  const t = useT();
  const setConfig = (key: string, value: string) =>
    onChange({ ...draft, config: { ...draft.config, [key]: value } });

  return (
    <div className="space-y-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("ch.destType")}>
          <Select
            value={draft.type}
            disabled={!writable}
            onChange={(e) => onChange({ ...draft, type: e.target.value as DestinationType, config: {}, headersText: "" })}
          >
            {TYPES.map((type) => (
              <option key={type} value={type}>
                {t(`dest.type.${type}` as never)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t("ch.destName")}>
          <Input
            value={draft.name}
            disabled={!writable}
            placeholder={draft.type}
            onChange={(e) => onChange({ ...draft, name: e.target.value })}
          />
        </Field>
      </div>

      <Field label={t("ch.destMinPriority")} hint={t("ch.destMinPriorityHint")}>
        <Select
          value={draft.min_priority}
          disabled={!writable}
          onChange={(e) => onChange({ ...draft, min_priority: e.target.value as Priority })}
        >
          {PRIORITIES.map((p) => (
            <option key={p} value={p}>
              {t(`priority.${p}` as never)}
            </option>
          ))}
        </Select>
      </Field>

      {draft.type === "bark" && (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t("dest.barkKey")} hint={t("dest.secretHint")}>
            <Input
              type="password"
              value={stringValue(draft.config, "device_key")}
              disabled={!writable}
              onChange={(e) => setConfig("device_key", e.target.value)}
            />
          </Field>
          <Field label={t("dest.barkServer")}>
            <Input
              value={stringValue(draft.config, "server")}
              disabled={!writable}
              placeholder="https://api.day.app"
              onChange={(e) => setConfig("server", e.target.value)}
            />
          </Field>
        </div>
      )}

      {draft.type === "ntfy" && (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t("dest.ntfyTopic")}>
            <Input
              value={stringValue(draft.config, "topic")}
              disabled={!writable}
              onChange={(e) => setConfig("topic", e.target.value)}
            />
          </Field>
          <Field label={t("dest.ntfyServer")}>
            <Input
              value={stringValue(draft.config, "server")}
              disabled={!writable}
              placeholder="https://ntfy.sh"
              onChange={(e) => setConfig("server", e.target.value)}
            />
          </Field>
          <Field label={t("dest.ntfyToken")} hint={t("dest.secretHint")}>
            <Input
              type="password"
              value={stringValue(draft.config, "token")}
              disabled={!writable}
              onChange={(e) => setConfig("token", e.target.value)}
            />
          </Field>
        </div>
      )}

      {draft.type === "webhook" && (
        <div className="space-y-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t("dest.webhookUrl")} hint={t("dest.secretHint")}>
              <Input
                value={stringValue(draft.config, "url")}
                disabled={!writable}
                onChange={(e) => setConfig("url", e.target.value)}
              />
            </Field>
            <Field label={t("dest.webhookMethod")}>
              <Input
                value={stringValue(draft.config, "method") || "POST"}
                disabled={!writable}
                onChange={(e) => setConfig("method", e.target.value)}
              />
            </Field>
          </div>
          <Field label={t("dest.webhookHeaders")} hint={t("dest.headersHint")}>
            <Textarea
              rows={2}
              value={draft.headersText}
              disabled={!writable}
              placeholder='{"Authorization": "Bearer token"}'
              onChange={(e) => onChange({ ...draft, headersText: e.target.value })}
            />
          </Field>
        </div>
      )}

      <SwitchRow
        label={t("ch.destEnabled")}
        checked={draft.enabled}
        onCheckedChange={(enabled) => onChange({ ...draft, enabled })}
      />
    </div>
  );
}

export function DestinationForm({
  channelId,
  draft,
  open,
  onOpenChange,
  onSaved,
}: {
  channelId: string;
  draft: DestinationDraft;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSaved?: () => void;
}) {
  const t = useT();
  const createDestination = useCreateDestination();
  const updateDestination = useUpdateDestination();
  const [current, setCurrent] = useState<DestinationDraft>(draft);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    let input: CreateChannelDestinationRequest;
    try {
      input = draftToInput(current);
    } catch {
      toast(t("toast.invalidHeaders"), { tone: "error" });
      return;
    }
    const done = {
      onSuccess: () => {
        toast(current.id ? t("toast.destUpdated") : t("toast.destCreated"));
        onSaved?.();
        onOpenChange(false);
      },
      onError: (err: Error) => toast(err.message, { tone: "error" }),
    };
    if (current.id) {
      updateDestination.mutate(
        { channelId, destinationId: current.id, input },
        done,
      );
    } else {
      createDestination.mutate({ channelId, input }, done);
    }
  };

  const pending = createDestination.isPending || updateDestination.isPending;

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title={current.id ? t("ch.destEditTitle") : t("ch.destAddTitle")}
    >
      <form onSubmit={submit} className="space-y-4">
        <DestinationEditor draft={current} onChange={setCurrent} />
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
