import { useEffect, useState } from "react";
import { Laptop, MonitorSmartphone, Pencil, Sliders, Smartphone, Trash2, type LucideIcon } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { ConfirmDialog, Modal, SectionCard, SwitchRow } from "@/components/ui/primitives";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { EmptyState } from "@/components/common/EmptyState";
import {
  useDevices,
  useDeviceSubscriptions,
  usePushSubscriptions,
  useRegisterDevice,
  useRevokeDevice,
  useUpdateDevice,
  useUpdateDeviceSubscriptions,
} from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { timeAgo } from "@/utils";
import { getInstallationId } from "@/api/devices";
import type { Device, DeviceChannelSubscription, Priority, UpdateDeviceRequest } from "@/api/types";

const PLATFORM_ICON: Record<Device["platform"], LucideIcon> = {
  web: MonitorSmartphone,
  ios_pwa: Smartphone,
  android_pwa: Smartphone,
  desktop_pwa: Laptop,
  unknown: MonitorSmartphone,
};

export function DevicesPage() {
  const t = useT();
  const devices = useDevices();
  const subscriptions = usePushSubscriptions().data ?? [];
  const revokeDevice = useRevokeDevice();
  const register = useRegisterDevice();

  const [revoking, setRevoking] = useState<Device | null>(null);
  const [editingDevice, setEditingDevice] = useState<Device | null>(null);
  const [subscribingDevice, setSubscribingDevice] = useState<Device | null>(null);

  // Register this browser once on entry (idempotent by installation_id).
  useEffect(() => {
    register.mutate(undefined, {
      onError: () => {
        // Registration failures surface through the devices list error state
      },
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const installationId = getInstallationId();
  const current = devices.data?.find((d) => d.installation_id === installationId);
  const others = (devices.data ?? []).filter((d) => d.installation_id !== installationId);
  const subsFor = (deviceId: string) => subscriptions.filter((s) => s.device_id === deviceId);

  return (
    <PageBody>
      <PageHeader title={t("dev.title")} description={t("dev.desc")} />

      {current && (
        <SectionCard title={t("dev.thisDevice")} className="mt-4" action={<Badge variant="brand">{t("dev.you")}</Badge>}>
          <DeviceRow
            device={current}
            subscriptionCount={subsFor(current.id).length}
            onEdit={() => setEditingDevice(current)}
            onSubscriptions={() => setSubscribingDevice(current)}
            onRevoke={() => setRevoking(current)}
          />
        </SectionCard>
      )}

      <SectionCard title={t("dev.others", { n: others.length })} className="mt-3">
        {devices.isLoading ? (
          <p className="py-6 text-center text-[13px] text-ink-tertiary">{t("list.loadingMore")}</p>
        ) : devices.isError ? (
          <EmptyState icon={<MonitorSmartphone />} title={t("list.loadFailed")} />
        ) : others.length === 0 ? (
          <EmptyState icon={<MonitorSmartphone />} title={t("dev.noOthers")} description={t("dev.noOthersDesc")} />
        ) : (
          <ul className="divide-y divide-line/70">
            {others.map((d) => (
              <li key={d.id}>
                <DeviceRow
                  device={d}
                  subscriptionCount={subsFor(d.id).length}
                  onEdit={() => setEditingDevice(d)}
                  onSubscriptions={() => setSubscribingDevice(d)}
                  onRevoke={() => setRevoking(d)}
                />
              </li>
            ))}
          </ul>
        )}
      </SectionCard>

      {editingDevice && (
        <DeviceEditModal
          device={editingDevice}
          open={Boolean(editingDevice)}
          onOpenChange={(open) => !open && setEditingDevice(null)}
        />
      )}

      {subscribingDevice && (
        <DeviceSubscriptionsModal
          device={subscribingDevice}
          open={Boolean(subscribingDevice)}
          onOpenChange={(open) => !open && setSubscribingDevice(null)}
        />
      )}

      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(v) => (v ? undefined : setRevoking(null))}
        title={t("dev.revokeTitle", { n: revoking?.name ?? "" })}
        description={t("dev.revokeDesc")}
        confirmLabel={t("dev.revokeConfirm")}
        destructive
        onConfirm={() => {
          if (!revoking) return;
          revokeDevice.mutate(revoking.id, {
            onSuccess: () => toast(t("toast.revoked", { n: revoking.name })),
            onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
          });
        }}
      />
    </PageBody>
  );
}

function DeviceRow({
  device,
  subscriptionCount,
  onEdit,
  onSubscriptions,
  onRevoke,
}: {
  device: Device;
  subscriptionCount: number;
  onEdit: () => void;
  onSubscriptions: () => void;
  onRevoke: () => void;
}) {
  const t = useT();
  const Icon = PLATFORM_ICON[device.platform] ?? MonitorSmartphone;


  return (
    <div className="flex flex-wrap items-center gap-3 py-3">
      <span className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-line bg-surface-muted text-ink-secondary">
        <Icon className="size-4" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[14px] font-semibold text-ink">{device.name}</span>
          <code className="rounded bg-surface-muted px-1.5 py-0.5 font-mono text-[11px] text-ink-secondary">
            {device.identifier}
          </code>
          <Badge>{t(`dev.platform.${device.platform}` as never)}</Badge>
          {device.delivery_type === "bark" ? (
            <Badge variant="brand">Bark</Badge>
          ) : device.delivery_type === "webhook" ? (
            <Badge variant="neutral">Webhook</Badge>
          ) : device.delivery_type === "all" ? (
            <Badge variant="high">All Channels</Badge>
          ) : (
            <Badge variant="success">Web Push</Badge>
          )}
          {subscriptionCount > 0 ? (
            <Badge variant="success">{t("dev.pushCount", { n: subscriptionCount })}</Badge>
          ) : (
            <Badge variant="neutral">{t("dev.badgeNone")}</Badge>
          )}
        </div>
        <div className="mt-0.5 text-[12px] text-ink-tertiary">
          {t("dev.lastSeen", { s: device.last_seen_at ? timeAgo(device.last_seen_at) : t("src.never") })}
        </div>
      </div>
      <div className="flex items-center gap-1">
        <Button variant="ghost" size="sm" onClick={onSubscriptions} title={t("dev.subscriptions")}>
          <Sliders className="size-3.5" />
          <span className="hidden sm:inline">{t("dev.subscriptions")}</span>
        </Button>
        <Button variant="ghost" size="sm" onClick={onEdit} title={t("common.edit")}>
          <Pencil className="size-3.5" />
          <span className="hidden sm:inline">{t("common.edit")}</span>
        </Button>
        <Button variant="ghost" size="sm" className="hover:text-danger" onClick={onRevoke} title={t("dev.revoke")}>
          <Trash2 className="size-3.5" />
        </Button>
      </div>
    </div>
  );
}

function DeviceEditModal({
  device,
  open,
  onOpenChange,
}: {
  device: Device;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useT();
  const updateDevice = useUpdateDevice();

  const [name, setName] = useState(device.name);
  const [identifier, setIdentifier] = useState(device.identifier);
  const [deliveryType, setDeliveryType] = useState<NonNullable<UpdateDeviceRequest["delivery_type"]>>(
    device.delivery_type || "webpush",
  );

  const cfg = (device.delivery_config as Record<string, unknown> | null) ?? {};
  const [barkKey, setBarkKey] = useState(typeof cfg.bark_key === "string" ? cfg.bark_key : typeof cfg.device_key === "string" ? cfg.device_key : "");
  const [barkServer, setBarkServer] = useState(typeof cfg.bark_server === "string" ? cfg.bark_server : typeof cfg.server === "string" ? cfg.server : "");
  const [webhookUrl, setWebhookUrl] = useState(typeof cfg.webhook_url === "string" ? cfg.webhook_url : typeof cfg.url === "string" ? cfg.url : "");
  const [webhookHeaders, setWebhookHeaders] = useState(
    cfg.headers ? JSON.stringify(cfg.headers, null, 2) : "",
  );

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !identifier.trim()) return;

    const delivery_config: Record<string, unknown> = {};
    if (deliveryType === "bark" || deliveryType === "all") {
      if (barkKey.trim()) {
        delivery_config.bark_key = barkKey.trim();
        if (barkServer.trim()) delivery_config.bark_server = barkServer.trim();
      }
    }
    if (deliveryType === "webhook" || deliveryType === "all") {
      if (webhookUrl.trim()) {
        delivery_config.webhook_url = webhookUrl.trim();
        if (webhookHeaders.trim()) {
          try {
            delivery_config.headers = JSON.parse(webhookHeaders.trim());
          } catch {
            toast("Webhook headers must be valid JSON", { tone: "error" });
            return;
          }
        }
      }
    }

    updateDevice.mutate(
      {
        id: device.id,
        input: {
          name: name.trim(),
          identifier: identifier.trim().toLowerCase(),
          delivery_type: deliveryType,
          delivery_config,
        },
      },
      {
        onSuccess: () => {
          toast(t("toast.renamed"));
          onOpenChange(false);
        },
        onError: (err) => toast(err.message, { tone: "error" }),
      },
    );
  };

  return (
    <Modal open={open} onOpenChange={onOpenChange} title={t("dev.editTitle")}>
      <form onSubmit={handleSubmit} className="space-y-4">
        <Field label={t("dev.deviceName")}>
          <Input value={name} onChange={(e) => setName(e.target.value)} required />
        </Field>

        <Field label={t("dev.identifier")} hint={t("dev.identifierHint")}>
          <Input
            value={identifier}
            onChange={(e) => setIdentifier(e.target.value.toLowerCase())}
            pattern="^[a-z0-9][a-z0-9_-]{0,63}$"
            required
          />
        </Field>

        <Field label={t("dev.deliveryType")}>
          <Select value={deliveryType} onChange={(e) => setDeliveryType(e.target.value as NonNullable<UpdateDeviceRequest["delivery_type"]>)}>
            <option value="webpush">{t("dev.deliveryWebpush")}</option>
            <option value="bark">{t("dev.deliveryBark")}</option>
            <option value="webhook">{t("dev.deliveryWebhook")}</option>
            <option value="all">{t("dev.deliveryAll")}</option>
          </Select>
        </Field>

        {(deliveryType === "bark" || deliveryType === "all") && (
          <div className="space-y-3 rounded-lg border border-line bg-surface-muted/50 p-3">
            <Field label={t("dev.barkKey")}>
              <Input
                value={barkKey}
                onChange={(e) => setBarkKey(e.target.value)}
                placeholder="e.g. bX83kdf9..."
                required={deliveryType === "bark"}
              />
            </Field>
            <Field label={t("dev.barkServer")}>
              <Input
                value={barkServer}
                onChange={(e) => setBarkServer(e.target.value)}
                placeholder="https://api.day.app (留空默认官方)"
              />
            </Field>
          </div>
        )}

        {(deliveryType === "webhook" || deliveryType === "all") && (
          <div className="space-y-3 rounded-lg border border-line bg-surface-muted/50 p-3">
            <Field label={t("dev.webhookUrl")}>
              <Input
                value={webhookUrl}
                onChange={(e) => setWebhookUrl(e.target.value)}
                placeholder="https://example.com/webhook"
                required={deliveryType === "webhook"}
              />
            </Field>
            <Field label={t("dev.webhookHeaders")}>
              <Textarea
                rows={2}
                value={webhookHeaders}
                onChange={(e) => setWebhookHeaders(e.target.value)}
                placeholder='{"Authorization": "Bearer token"}'
              />
            </Field>
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="subtle" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="primary" disabled={updateDevice.isPending}>
            {t("common.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

function DeviceSubscriptionsModal({
  device,
  open,
  onOpenChange,
}: {
  device: Device;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useT();
  const subsQuery = useDeviceSubscriptions(device.id);
  const updateSubs = useUpdateDeviceSubscriptions();

  const [subscriptions, setSubscriptions] = useState<DeviceChannelSubscription[]>([]);

  useEffect(() => {
    if (subsQuery.data) {
      setSubscriptions(subsQuery.data);
    }
  }, [subsQuery.data]);

  const toggleChannel = (slug: string, enabled: boolean) => {
    setSubscriptions((prev) =>
      prev.map((s) => (s.channel_slug === slug ? { ...s, enabled } : s)),
    );
  };

  const changeMinPriority = (slug: string, min_priority: Priority) => {
    setSubscriptions((prev) =>
      prev.map((s) => (s.channel_slug === slug ? { ...s, min_priority } : s)),
    );
  };

  const handleSave = () => {
    updateSubs.mutate(
      {
        deviceId: device.id,
        input: {
          subscriptions: subscriptions.map((s) => ({
            channel_slug: s.channel_slug,
            enabled: s.enabled,
            min_priority: s.min_priority as Priority,
          })),
        },
      },
      {
        onSuccess: () => {
          toast(t("dev.subSaved"));
          onOpenChange(false);
        },
        onError: (err) => toast(err.message, { tone: "error" }),
      },
    );
  };

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title={t("dev.subTitle", { n: device.name })}
      description={t("dev.subDesc")}
    >
      <div className="space-y-4">
        {subsQuery.isLoading ? (
          <p className="py-6 text-center text-[13px] text-ink-tertiary">{t("list.loadingMore")}</p>
        ) : subscriptions.length === 0 ? (
          <p className="py-6 text-center text-[13px] text-ink-tertiary">{t("dev.subEmpty")}</p>
        ) : (
          <div className="divide-y divide-line rounded-lg border border-line">
            {subscriptions.map((sub) => (
              <div key={sub.channel_slug} className="flex items-center justify-between gap-3 p-3">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="text-[13.5px] font-medium text-ink">{sub.channel_name}</span>
                    <code className="rounded bg-surface-muted px-1.5 py-0.2 font-mono text-[11px] text-ink-tertiary">
                      {sub.channel_slug}
                    </code>
                  </div>
                </div>
                <div className="flex items-center gap-3">
                  {sub.enabled && (
                    <Select
                      value={sub.min_priority}
                      onChange={(e) => changeMinPriority(sub.channel_slug, e.target.value as Priority)}
                      className="h-7 text-[12px]"
                      title={t("dev.minPriority")}
                    >
                      <option value="low">{t("priority.low")}</option>
                      <option value="normal">{t("priority.normal")}</option>
                      <option value="high">{t("priority.high")}</option>
                      <option value="critical">{t("priority.critical")}</option>
                    </Select>
                  )}
                  <SwitchRow
                    checked={sub.enabled}
                    onCheckedChange={(checked) => toggleChannel(sub.channel_slug, checked)}
                    label=""
                  />
                </div>
              </div>
            ))}
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="subtle" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            type="button"
            variant="primary"
            onClick={handleSave}
            disabled={updateSubs.isPending || subsQuery.isLoading}
          >
            {t("common.save")}
          </Button>
        </div>
      </div>
    </Modal>
  );
}
