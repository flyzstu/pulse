import { useEffect, useState } from "react";
import { Laptop, MonitorSmartphone, Smartphone, Trash2, type LucideIcon } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { ConfirmDialog, SectionCard } from "@/components/ui/primitives";
import { EmptyState } from "@/components/common/EmptyState";
import { useDevices, usePushSubscriptions, useRegisterDevice, useRevokeDevice } from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { timeAgo } from "@/utils";
import { getInstallationId } from "@/api/devices";
import type { Device } from "@/api/types";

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

  // Register this browser once on entry (idempotent by installation_id).
  useEffect(() => {
    register.mutate(undefined, {
      onError: () => {
        // Registration failures surface through the devices list error state;
        // a silent retry happens on next visit.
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
          <ul>
            {others.map((d) => (
              <li key={d.id} className="border-b border-line/70 last:border-b-0">
                <DeviceRow device={d} subscriptionCount={subsFor(d.id).length} onRevoke={() => setRevoking(d)} />
              </li>
            ))}
          </ul>
        )}
      </SectionCard>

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
  onRevoke,
}: {
  device: Device;
  subscriptionCount: number;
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
          <Badge>{t(`dev.platform.${device.platform}` as never)}</Badge>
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
      <Button variant="ghost" size="sm" className="hover:text-danger" onClick={onRevoke}>
        <Trash2 className="size-3.5" /> {t("dev.revoke")}
      </Button>
    </div>
  );
}
