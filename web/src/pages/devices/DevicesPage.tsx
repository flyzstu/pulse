import { useEffect, useState } from "react";
import { Laptop, MonitorSmartphone, Pencil, Send, Smartphone, Trash2, type LucideIcon } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { ConfirmDialog, Modal, SectionCard } from "@/components/ui/primitives";
import { Field, Input, Select } from "@/components/ui/input";
import { EmptyState } from "@/components/common/EmptyState";
import {
  useDevices,
  usePushSubscriptions,
  useRegisterDevice,
  useRevokeDevice,
  useTestDevice,
  useUpdateDevice,
} from "@/api/hooks";
import { getInstallationId } from "@/api/devices";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { timeAgo } from "@/utils";
import type { Device, Priority } from "@/api/types";

const PLATFORM_ICON: Record<Device["platform"], LucideIcon> = {
  web: MonitorSmartphone,
  ios_pwa: Smartphone,
  android_pwa: Smartphone,
  android: Smartphone,
  ios: Smartphone,
  desktop_pwa: Laptop,
  unknown: MonitorSmartphone,
};

const PRIORITIES: Priority[] = ["low", "normal", "high", "critical"];

export function DevicesPage() {
  const t = useT();
  const devices = useDevices();
  const subscriptions = usePushSubscriptions().data ?? [];
  const revokeDevice = useRevokeDevice();
  const register = useRegisterDevice();
  const testDevice = useTestDevice();

  const [revoking, setRevoking] = useState<Device | null>(null);
  const [editingDevice, setEditingDevice] = useState<Device | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);

  // Register this browser once on entry (idempotent by installation_id).
  useEffect(() => {
    register.mutate(undefined, {
      onError: () => {
        // Registration failures surface through the devices list error state.
      },
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const installationId = getInstallationId();
  const current = devices.data?.find((d) => d.installation_id === installationId);
  const others = (devices.data ?? []).filter((d) => d.installation_id !== installationId);
  const subsFor = (deviceId: string) => subscriptions.filter((s) => s.device_id === deviceId);

  const handleTest = (dev: Device) => {
    setTestingId(dev.id);
    testDevice.mutate(dev.id, {
      onSuccess: (res) => toast(res.message || t("toast.testDelivered", { n: dev.name })),
      onError: (err) => toast(err.message || t("toast.actionFailed"), { tone: "error" }),
      onSettled: () => setTestingId(null),
    });
  };

  return (
    <PageBody>
      <PageHeader title={t("dev.title")} description={t("dev.desc")} />

      {current && (
        <section className="mt-4 rounded-2xl border border-primary/20 bg-primary-container/35 p-5">
          <div className="mb-2 flex items-center justify-between gap-3">
            <h2 className="text-title-md text-on-surface">{t("dev.thisDevice")}</h2>
            <Badge variant="brand">{t("dev.you")}</Badge>
          </div>
          <DeviceRow
            device={current}
            subscriptionCount={subsFor(current.id).length}
            isTesting={testingId === current.id}
            onTest={() => handleTest(current)}
            onEdit={() => setEditingDevice(current)}
            onRevoke={() => setRevoking(current)}
          />
        </section>
      )}

      <SectionCard title={t("dev.others", { n: others.length })} className="mt-3">
        {devices.isLoading ? (
          <p className="py-6 text-center text-body-md text-on-surface-variant">{t("list.loadingMore")}</p>
        ) : devices.isError ? (
          <EmptyState icon={<MonitorSmartphone />} title={t("list.loadFailed")} />
        ) : others.length === 0 ? (
          <EmptyState icon={<MonitorSmartphone />} title={t("dev.noOthers")} description={t("dev.noOthersDesc")} />
        ) : (
          <ul className="divide-y divide-outline-variant/60">
            {others.map((d) => (
              <li key={d.id}>
                <DeviceRow
                  device={d}
                  subscriptionCount={subsFor(d.id).length}
                  isTesting={testingId === d.id}
                  onTest={() => handleTest(d)}
                  onEdit={() => setEditingDevice(d)}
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
  isTesting,
  onTest,
  onEdit,
  onRevoke,
}: {
  device: Device;
  subscriptionCount: number;
  isTesting: boolean;
  onTest: () => void;
  onEdit: () => void;
  onRevoke: () => void;
}) {
  const t = useT();
  const Icon = PLATFORM_ICON[device.platform] ?? MonitorSmartphone;

  return (
    <div className="flex items-center gap-3 py-3">
      <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-high text-on-surface-variant">
        <Icon className="size-5" aria-hidden="true" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="truncate text-title-md text-on-surface">{device.name}</span>
          {device.fcm_enabled && (
            <Badge variant="success">{t("dev.badgeFcm")}</Badge>
          )}
          {subscriptionCount > 0 ? (
            <Badge variant="success">{t("dev.pushCount", { n: subscriptionCount })}</Badge>
          ) : (
            !device.fcm_enabled && <Badge variant="neutral">{t("dev.badgeNone")}</Badge>
          )}
        </div>
        <div className="mt-0.5 truncate text-label-md text-on-surface-variant">
          <span className="font-mono">{device.identifier}</span>
          {" · "}
          {t(`dev.platform.${device.platform}` as never)}
          {" · "}
          {t(`priority.${device.min_priority}` as never)}
          {" · "}
          {t("dev.lastSeen", { s: device.last_seen_at ? timeAgo(device.last_seen_at) : t("common.never") })}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-0.5">
        <Button
          variant="text"
          size="icon"
          onClick={onTest}
          disabled={isTesting}
          title={t("dev.test")}
          aria-label={t("dev.test")}
        >
          <Send className="size-4" aria-hidden="true" />
        </Button>
        <Button
          variant="text"
          size="icon"
          onClick={onEdit}
          title={t("common.edit")}
          aria-label={t("common.edit")}
        >
          <Pencil className="size-4" aria-hidden="true" />
        </Button>
        <Button
          variant="text"
          size="icon"
          className="text-error"
          onClick={onRevoke}
          title={t("dev.revoke")}
          aria-label={t("dev.revoke")}
        >
          <Trash2 className="size-4" aria-hidden="true" />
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
  const [minPriority, setMinPriority] = useState<Priority>(device.min_priority);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !identifier.trim()) return;
    updateDevice.mutate(
      {
        id: device.id,
        input: {
          name: name.trim(),
          identifier: identifier.trim().toLowerCase(),
          min_priority: minPriority,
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

        <Field label={t("dev.minPriority")} hint={t("dev.minPriorityHint")}>
          <Select value={minPriority} onChange={(e) => setMinPriority(e.target.value as Priority)}>
            {PRIORITIES.map((p) => (
              <option key={p} value={p}>
                {t(`priority.${p}` as never)}
              </option>
            ))}
          </Select>
        </Field>

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="tonal" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" variant="filled" disabled={updateDevice.isPending}>
            {t("common.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
