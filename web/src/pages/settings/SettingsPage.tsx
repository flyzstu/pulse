import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { BellRing, ChevronRight, KeyRound, Monitor, Moon, ShieldCheck, Smartphone, Sun, Tags } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Field, Input, Select } from "@/components/ui/input";
import { SectionCard, Segmented, SwitchRow } from "@/components/ui/primitives";
import { useChannels, useDevices, usePushSubscriptions, useServerSettings, useUpdateServerSettings } from "@/api/hooks";
import { useLocalPrefs, type AccentScheme } from "@/stores/settings";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { detectCapability, isIOS, isStandalone, permissionKey } from "@/push/capability";
import { usePushFlow } from "@/push/service";
import { getInstallationId } from "@/api/devices";
import type { ThemeMode } from "@/api/types";

const BASE_TIMEZONES = Array.from(
  new Set([
    Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
    "UTC",
    "America/Los_Angeles",
    "America/New_York",
    "Europe/Berlin",
    "Asia/Shanghai",
    "Asia/Tokyo",
  ]),
);

export function SettingsPage() {
  const t = useT();
  const navigate = useNavigate();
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
  const timezones =
    quiet?.timezone && !BASE_TIMEZONES.includes(quiet.timezone)
      ? [quiet.timezone, ...BASE_TIMEZONES]
      : BASE_TIMEZONES;

  return (
    <PageBody>
      <PageHeader title={t("set.title")} description={t("set.desc")} />

      <div className="mt-4 space-y-6">
        {/* ---------------------------- channels shortcut (mobile 4-tab) ---------------------------- */}
        <section className="md:hidden">
          <SectionCard>
            <button
              type="button"
              onClick={() => void navigate("/channels")}
              className="flex w-full items-center justify-between gap-3 text-left"
            >
              <span className="flex min-w-0 items-center gap-3">
                <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-primary-container text-on-primary-container">
                  <Tags className="size-5" aria-hidden="true" />
                </span>
                <span className="min-w-0">
                  <span className="block text-title-sm text-on-surface">{t("ch.title")}</span>
                  <span className="block truncate text-body-sm text-on-surface-variant">
                    {channels.map((c) => c.slug).join(" · ") || t("ch.subtitle")}
                  </span>
                </span>
              </span>
              <ChevronRight className="size-5 shrink-0 text-on-surface-variant" aria-hidden="true" />
            </button>
          </SectionCard>
        </section>

        {/* ---------------------------- server settings ---------------------------- */}
        <section>
          <h2 className="mb-2 px-1 text-label-lg text-primary">{t("set.serverSection")}</h2>
          <SectionCard>
            <p className="mb-3 text-body-md text-on-surface-variant">{t("set.serverNote")}</p>

            {settings.isLoading ? (
              <p className="text-body-md text-on-surface-variant">{t("list.loadingMore")}</p>
            ) : settings.isError ? (
              <p className="text-body-md text-error">{t("list.loadFailed")}</p>
            ) : settings.data ? (
              <div className="space-y-4">
                <div>
                  <p className="mb-1.5 text-label-lg text-on-surface-variant">{t("set.theme")}</p>
                  <Segmented<ThemeMode>
                    value={settings.data.theme}
                    onChange={(v) => patch({ theme: v })}
                    options={[
                      { value: "light", label: t("set.themeLight"), icon: Sun },
                      { value: "dark", label: t("set.themeDark"), icon: Moon },
                      { value: "system", label: t("set.themeSystem"), icon: Monitor },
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

                <div className="border-t border-outline-variant/60 pt-3">
                  <SwitchRow
                    label={t("set.quietEnable")}
                    checked={quiet?.enabled ?? false}
                    onCheckedChange={(v) =>
                      patch({
                        quiet_hours: {
                          enabled: v,
                          start: quiet?.start ?? "22:00",
                          end: quiet?.end ?? "08:00",
                          timezone: quiet?.timezone ?? BASE_TIMEZONES[0],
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
                            value={quiet?.timezone ?? BASE_TIMEZONES[0]}
                            onChange={(e) => patch({ quiet_hours: { ...quiet, timezone: e.target.value } })}
                          >
                            {timezones.map((tz) => (
                              <option key={tz} value={tz}>
                                {tz}
                              </option>
                            ))}
                          </Select>
                        </Field>
                      </div>
                      <p className="col-span-2 text-label-md text-on-surface-variant">{t("set.quietHint")}</p>
                    </div>
                  )}
                </div>
              </div>
            ) : null}
          </SectionCard>
        </section>

        {/* ----------------------- web push (this device) ------------------------ */}
        <section>
          <h2 className="mb-2 px-1 text-label-lg text-primary">Web Push</h2>
          <SectionCard>
            <div className="space-y-3">
              <div className="flex items-start gap-3">
                <span
                  className={`flex size-10 shrink-0 items-center justify-center rounded-full ${
                    mySubscriptions > 0
                      ? "bg-success-container text-on-success-container"
                      : "bg-surface-high text-on-surface-variant"
                  }`}
                >
                  <Smartphone className="size-5" aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1">
                  <p className="text-title-sm text-on-surface">{t("set.pushStatus")}</p>
                  <p className="mt-0.5 text-body-md text-on-surface-variant">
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
                  <Button variant="outlined" size="sm" onClick={() => void unsubscribePush()}>
                    {t("set.pushDisable")}
                  </Button>
                ) : (
                  <Button
                    variant="filled"
                    size="sm"
                    onClick={() => void subscribePush()}
                    disabled={!capability?.pushAvailable}
                  >
                    <BellRing className="size-4" aria-hidden="true" /> {t("set.pushEnable")}
                  </Button>
                )}
              </div>
              {capability && !capability.pushAvailable && capability.reasonKey ? (
                <p className="text-label-md text-on-surface-variant">
                  {t(`pushReason.${capability.reasonKey}` as never)}
                </p>
              ) : null}
              {!capability?.pushAvailable && isIOS() && (
                <p className="text-label-md text-on-surface-variant">{t("pushReason.iosStandalone")}</p>
              )}
            </div>
          </SectionCard>
        </section>

        <section>
          <h2 className="mb-2 px-1 text-label-lg text-primary">{t("set.apiIntegrationTitle")}</h2>
          <SectionCard>
            <div className="flex items-start gap-3 rounded-xl bg-tertiary-container/45 p-3 text-on-surface">
              <KeyRound className="mt-0.5 size-4 shrink-0 text-on-tertiary-container" aria-hidden="true" />
              <p className="text-body-md leading-relaxed">{t("set.apiIntegrationDesc")}</p>
            </div>
            <ul className="mt-2.5 space-y-1.5 text-body-md text-on-surface-variant">
              <li className="flex gap-2">
                <ShieldCheck className="mt-0.5 size-3.5 shrink-0 text-success" aria-hidden="true" />
                {t("set.noteSecure")}
              </li>
            </ul>
          </SectionCard>
        </section>

        {/* ---------------------------- local preferences --------------------------- */}
        <section>
          <h2 className="mb-2 px-1 text-label-lg text-primary">{t("set.localSection")}</h2>
          <SectionCard>
            <p className="mb-3 text-body-md text-on-surface-variant">{t("set.localNote")}</p>
            <div className="space-y-4">
              <div>
                <p className="mb-1.5 text-label-lg text-on-surface-variant">{t("set.accent")}</p>
                <Segmented<AccentScheme>
                  value={localPrefs.accent}
                  onChange={(v) => localPrefs.update({ accent: v })}
                  options={[
                    { value: "green", label: t("set.accentGreen") },
                    { value: "blue", label: t("set.accentBlue") },
                  ]}
                />
              </div>
              <div>
                <p className="mb-1.5 text-label-lg text-on-surface-variant">{t("set.language")}</p>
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
                <p className="mb-1.5 text-label-lg text-on-surface-variant">{t("set.density")}</p>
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
                <p className="mb-1.5 text-label-lg text-on-surface-variant">{t("set.timeFormat")}</p>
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
        </section>
      </div>
    </PageBody>
  );
}
