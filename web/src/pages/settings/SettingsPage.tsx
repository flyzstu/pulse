import { useEffect, useState } from "react";
import { BellRing, KeyRound, ShieldCheck, Smartphone } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Field, Input, Select } from "@/components/ui/input";
import { SectionCard, Segmented, SwitchRow } from "@/components/ui/primitives";
import { useChannels, useDevices, usePushSubscriptions, useServerSettings, useUpdateServerSettings } from "@/api/hooks";
import { useLocalPrefs } from "@/stores/settings";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { detectCapability, isIOS, isStandalone, permissionKey } from "@/push/capability";
import { usePushFlow } from "@/push/service";
import { getInstallationId } from "@/api/devices";
import type { ThemeMode } from "@/api/types";
import { DeliveryTargetsSection } from "./DeliveryTargetsSection";

const TIMEZONES = [
  Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
  "UTC",
  "America/Los_Angeles",
  "America/New_York",
  "Europe/Berlin",
  "Asia/Shanghai",
  "Asia/Tokyo",
];

export function SettingsPage() {
  const t = useT();
  const settings = useServerSettings();
  const updateSettings = useUpdateServerSettings();
  const channels = useChannels().data ?? [];
  const subscriptions = usePushSubscriptions().data ?? [];
  const pushFlow = usePushFlow();
  const localPrefs = useLocalPrefs();
  const [capability, setCapability] = useState<ReturnType<typeof detectCapability> | null>(null);

  useEffect(() => {
    setCapability(detectCapability());
  }, []);

  const installationId = getInstallationId();
  const devices = useDevices();
  const currentDevice = (devices.data ?? []).find((d) => d.installation_id === installationId);
  const mySubscriptions = subscriptions.filter((s) => s.device_id === currentDevice?.id).length;

  const patch = (input: Parameters<typeof updateSettings.mutate>[0]) =>
    updateSettings.mutate(input, {
      onError: () => toast(t("toast.settingsSaveFailed"), { tone: "error" }),
    });

  const subscribePush = async () => {
    const result = await pushFlow.subscribe();
    if (result.ok) {
      toast(t("toast.pushSubscribed"));
    } else {
      toast(t("toast.pushSubscribeFailed", { r: t(`pushFail.${result.reason}` as never) }), { tone: "error" });
    }
  };

  const unsubscribePush = async () => {
    const ok = await pushFlow.unsubscribe();
    toast(ok ? t("toast.pushUnsubscribed") : t("toast.actionFailed"), ok ? undefined : { tone: "error" });
  };

  const quiet = settings.data?.quiet_hours ?? null;

  return (
    <PageBody>
      <PageHeader title={t("set.title")} description={t("set.desc")} />

      {/* ---------------------------- server settings ---------------------------- */}
      <div className="mt-4 space-y-3">
        <SectionCard title={t("set.serverSection")}>
          <p className="mb-3 text-[12px] text-ink-tertiary">{t("set.serverNote")}</p>

          {settings.isLoading ? (
            <p className="text-[13px] text-ink-tertiary">{t("list.loadingMore")}</p>
          ) : settings.isError ? (
            <p className="text-[13px] text-danger">{t("list.loadFailed")}</p>
          ) : settings.data ? (
            <div className="space-y-4">
              <div>
                <p className="mb-1.5 text-[12.5px] font-medium text-ink-secondary">{t("set.theme")}</p>
                <Segmented<ThemeMode>
                  value={settings.data.theme}
                  onChange={(v) => patch({ theme: v })}
                  options={[
                    { value: "light", label: t("set.themeLight") },
                    { value: "dark", label: t("set.themeDark") },
                    { value: "system", label: t("set.themeSystem") },
                  ]}
                />
              </div>

              <Field label={t("set.defaultChannel")} htmlFor="default-channel">
                <Select
                  id="default-channel"
                  value={settings.data.default_channel}
                  onChange={(e) => patch({ default_channel: e.target.value })}
                >
                  {channels.map((c) => (
                    <option key={c.id} value={c.slug}>
                      {c.name}
                    </option>
                  ))}
                </Select>
              </Field>

              <SwitchRow
                label={t("set.pushEnabledLabel")}
                checked={settings.data.push_enabled}
                onCheckedChange={(v) => patch({ push_enabled: v })}
              />

              <div className="border-t border-line pt-3">
                <SwitchRow
                  label={t("set.quietEnable")}
                  checked={quiet?.enabled ?? false}
                  onCheckedChange={(v) =>
                    patch({
                      quiet_hours: {
                        enabled: v,
                        start: quiet?.start ?? "22:00",
                        end: quiet?.end ?? "08:00",
                        timezone: quiet?.timezone ?? TIMEZONES[0],
                      },
                    })
                  }
                />
                {quiet?.enabled && (
                  <div className="mt-2 grid grid-cols-2 gap-3">
                    <Field label={t("set.quietStart")}>
                      <Input
                        type="time"
                        value={quiet?.start ?? "22:00"}
                        onChange={(e) => patch({ quiet_hours: { ...quiet, start: e.target.value } })}
                      />
                    </Field>
                    <Field label={t("set.quietEnd")}>
                      <Input
                        type="time"
                        value={quiet?.end ?? "08:00"}
                        onChange={(e) => patch({ quiet_hours: { ...quiet, end: e.target.value } })}
                      />
                    </Field>
                    <div className="col-span-2">
                      <Field label={t("set.quietTimezone")}>
                        <Select
                          value={quiet?.timezone ?? TIMEZONES[0]}
                          onChange={(e) => patch({ quiet_hours: { ...quiet, timezone: e.target.value } })}
                        >
                          {TIMEZONES.map((tz) => (
                            <option key={tz} value={tz}>
                              {tz}
                            </option>
                          ))}
                        </Select>
                      </Field>
                    </div>
                    <p className="col-span-2 text-xs text-ink-tertiary">{t("set.quietHint")}</p>
                  </div>
                )}
              </div>
            </div>
          ) : null}
        </SectionCard>

        {/* ----------------------- web push (this device) ------------------------ */}
        <SectionCard title="Web Push">
          <div className="space-y-3">
            <div className="flex items-start gap-2.5">
              <Smartphone className={`mt-0.5 size-4 ${mySubscriptions > 0 ? "text-success" : "text-ink-tertiary"}`} />
              <div className="min-w-0 flex-1">
                <p className="text-[13px] font-medium text-ink">{t("set.pushStatus")}</p>
                <p className="mt-0.5 text-[12.5px] text-ink-secondary">
                  {currentDevice === undefined && devices.isLoading
                    ? t("list.loadingMore")
                    : mySubscriptions > 0
                      ? t("set.pushStatusActive")
                      : t("set.pushStatusNone")}
                </p>
                <div className="mt-2 flex flex-wrap gap-2">
                  {permissionKey() === "granted" ? (
                    <Badge variant="success">{t("perm.granted")}</Badge>
                  ) : permissionKey() === "denied" ? (
                    <Badge variant="high">{t("perm.denied")}</Badge>
                  ) : (
                    <Badge variant="neutral">{t("perm.default")}</Badge>
                  )}
                  {isStandalone() && <Badge variant="brand">{t("set.standaloneYes")}</Badge>}
                  {isIOS() && !isStandalone() && (
                    <Badge variant="neutral">{t("pushReason.iosStandalone")}</Badge>
                  )}
                </div>
              </div>
            </div>
            <div className="flex flex-wrap gap-2">
              {mySubscriptions > 0 ? (
                <Button variant="secondary" size="sm" onClick={() => void unsubscribePush()}>
                  {t("set.pushDisable")}
                </Button>
              ) : (
                <Button variant="primary" size="sm" onClick={() => void subscribePush()} disabled={!capability?.pushAvailable}>
                  <BellRing className="size-3.5" /> {t("set.pushEnable")}
                </Button>
              )}
            </div>
            {capability && !capability.pushAvailable && capability.reasonKey ? (
              <p className="text-xs text-ink-tertiary">{t(`pushReason.${capability.reasonKey}` as never)}</p>
            ) : null}
            {!capability?.pushAvailable && isIOS() && (
              <p className="text-xs text-ink-tertiary">{t("pushReason.iosStandalone")}</p>
            )}
          </div>
        </SectionCard>
        <DeliveryTargetsSection />


        <SectionCard title={t("set.apiIntegrationTitle")}>
          <div className="flex items-start gap-3 rounded-lg border border-line bg-surface-muted/60 p-3">
            <KeyRound className="mt-0.5 size-4 shrink-0 text-ink-tertiary" />
            <p className="text-[12.5px] leading-relaxed text-ink-secondary">{t("set.apiIntegrationDesc")}</p>
          </div>
          <ul className="mt-2.5 space-y-1.5 text-[12.5px] text-ink-secondary">
            <li className="flex gap-2">
              <ShieldCheck className="mt-0.5 size-3.5 shrink-0 text-success" />
              {t("set.noteSecure")}
            </li>
          </ul>
        </SectionCard>
      </div>

      {/* ---------------------------- local preferences --------------------------- */}
      <div className="mt-6 space-y-3">
        <SectionCard title={t("set.localSection")}>
          <p className="mb-3 text-[12px] text-ink-tertiary">{t("set.localNote")}</p>
          <div className="space-y-4">
            <div>
              <p className="mb-1.5 text-[12.5px] font-medium text-ink-secondary">{t("set.language")}</p>
              <Segmented
                value={localPrefs.language}
                onChange={(v) => localPrefs.update({ language: v })}
                options={[
                  { value: "system", label: t("set.langSystem") },
                  { value: "en", label: "English" },
                  { value: "zh", label: "简体中文" },
                ]}
              />
            </div>
            <div>
              <p className="mb-1.5 text-[12.5px] font-medium text-ink-secondary">{t("set.density")}</p>
              <Segmented
                value={localPrefs.density}
                onChange={(v) => localPrefs.update({ density: v })}
                options={[
                  { value: "comfortable", label: t("set.densityComfortable") },
                  { value: "compact", label: t("set.densityCompact") },
                ]}
              />
            </div>
            <div>
              <p className="mb-1.5 text-[12.5px] font-medium text-ink-secondary">{t("set.timeFormat")}</p>
              <Segmented
                value={localPrefs.timeFormat}
                onChange={(v) => localPrefs.update({ timeFormat: v })}
                options={[
                  { value: "auto", label: t("set.tfAuto") },
                  { value: "12h", label: t("set.tf12") },
                  { value: "24h", label: t("set.tf24") },
                ]}
              />
            </div>
            <SwitchRow
              label={t("set.markReadOnOpen")}
              description={t("set.markReadOnOpenDesc")}
              checked={localPrefs.markReadOnOpen}
              onCheckedChange={(v) => localPrefs.update({ markReadOnOpen: v })}
            />
          </div>
        </SectionCard>
      </div>
    </PageBody>
  );
}
