import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { Activity, ArrowRight, BellOff, CircleCheck, CircleDashed, Radio, Smartphone, Zap } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { SectionCard } from "@/components/ui/primitives";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SourceAvatar } from "@/components/common/meta";
import { useChannels, useMessagesPage, useStats } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useT, type TKey } from "@/i18n";
import { cn, isToday, timeAgo } from "@/utils";
import { detectCapability, isIOS } from "@/push/capability";

export function OverviewPage() {
  const t = useT();
  const navigate = useNavigate();
  const stats = useStats();
  const channels = useChannels().data ?? [];
  const recent = useMessagesPage({ limit: 50 });
  const status = useRealtime((s) => s.status);
  const [capability] = useState(() => detectCapability());

  const firstPage = recent.data?.pages.at(0);
  const fetchedMessages = firstPage?.data ?? [];
  const recentMessages = fetchedMessages.slice(0, 6);
  const todayCount = fetchedMessages.filter((m) => isToday(m.created_at)).length;
  const todayDisplay =
    todayCount === fetchedMessages.length && firstPage?.meta.has_more
      ? `${todayCount}+`
      : todayCount;
  const unread = stats.data?.unread ?? 0;

  const statsTiles = [
    { label: t("ov.total"), value: stats.data?.total ?? 0, focal: false },
    { label: t("ov.today"), value: todayDisplay, focal: false },
    { label: t("ov.unread"), value: unread, focal: unread > 0 },
    { label: t("ch.title"), value: channels.length, focal: false },
  ];

  return (
    <PageBody wide>
      <PageHeader title={t("ov.title")} description={t("ov.desc")} />

      <div className="mt-4 grid grid-cols-2 gap-3 md:grid-cols-4">
        {statsTiles.map((s) => (
          <div
            key={s.label}
            className={cn(
              "rounded-2xl p-5",
              s.focal ? "bg-primary-container text-on-primary-container" : "bg-surface-low",
            )}
          >
            <div className="text-headline-md tabular-nums">{s.value}</div>
            <div
              className={cn(
                "mt-1 text-body-md",
                s.focal ? "text-on-primary-container" : "text-on-surface-variant",
              )}
            >
              {s.label}
            </div>
          </div>
        ))}
      </div>

      <div className="mt-3 grid gap-3 md:grid-cols-2">
        <SectionCard title={t("ov.liveConnection")}>
          <div className="space-y-1">
            <StatusRow
              icon={<Radio className="size-5" aria-hidden="true" />}
              label={t("ov.websocket")}
              value={
                status === "connected"
                  ? t("ov.connected")
                  : status === "connecting"
                    ? t("conn.connecting")
                    : t("conn.offline")
              }
              tone={status === "connected" ? "good" : status === "connecting" ? "wait" : "bad"}
              hint={status === "connected" ? t("ov.liveHint") : undefined}
            />
            <div className="border-t border-outline-variant/60 pt-1">
              <PushStatusLine capability={capability} />
            </div>
          </div>
        </SectionCard>

        <SectionCard title="Web Push">
          <div className="space-y-3">
            <div className="flex items-start gap-3">
              <span
                className={cn(
                  "flex size-10 shrink-0 items-center justify-center rounded-full",
                  capability.supported && capability.pushAvailable
                    ? "bg-success-container text-on-success-container"
                    : "bg-warning-container text-on-warning-container",
                )}
              >
                {capability.supported && capability.pushAvailable ? (
                  <Zap className="size-5" aria-hidden="true" />
                ) : (
                  <BellOff className="size-5" aria-hidden="true" />
                )}
              </span>
              <p className="min-w-0 flex-1 text-body-md text-on-surface-variant">
                {capability.supported
                  ? capability.pushAvailable
                    ? t("ov.pushCanReceive")
                    : capability.reasonKey
                      ? t(`pushReason.${capability.reasonKey}` as TKey)
                      : null
                  : capability.reasonKey
                    ? t(`pushReason.${capability.reasonKey}` as TKey)
                    : null}
              </p>
            </div>
            <ul className="space-y-2 text-body-md text-on-surface-variant">
              <li className="flex items-center gap-2">
                {capability.permission === "granted" ? (
                  <CircleCheck className="size-4 shrink-0 text-success" aria-hidden="true" />
                ) : (
                  <CircleDashed className="size-4 shrink-0 text-on-surface-variant" aria-hidden="true" />
                )}
                {t("ov.permissionLine", { s: t(`perm.${capability.permission}` as TKey) })}
              </li>
              <li className="flex items-center gap-2">
                {capability.permission === "granted" && capability.supported ? (
                  <CircleCheck className="size-4 shrink-0 text-success" aria-hidden="true" />
                ) : (
                  <CircleDashed className="size-4 shrink-0 text-on-surface-variant" aria-hidden="true" />
                )}
                {channels.length > 0 ? t("ov.channelsCount", { n: channels.length }) : t("ch.none")}
              </li>
              <li className="flex items-center gap-2">
                {isIOS() ? (
                  <>
                    <Smartphone className="size-4 shrink-0 text-on-surface-variant" aria-hidden="true" />
                    {t("ov.iosHint")}
                  </>
                ) : (
                  <>
                    <CircleCheck className="size-4 shrink-0 text-success" aria-hidden="true" />
                    {t("ov.desktopHint")}
                  </>
                )}
              </li>
            </ul>
            <Button variant="tonal" size="sm" onClick={() => void navigate("/settings")}>
              {t("ov.manage")} <ArrowRight className="size-4" aria-hidden="true" />
            </Button>
          </div>
        </SectionCard>
      </div>

      <SectionCard
        title={t("ov.recent")}
        className="mt-3"
        action={
          <Button variant="text" size="sm" onClick={() => void navigate("/inbox")}>
            {t("ov.openInbox")}
          </Button>
        }
      >
        <ul className="space-y-1">
          {recentMessages.map((m) => {
            const channelName = channels.find((c) => c.slug === m.channel)?.name ?? m.channel;
            return (
              <li key={m.id}>
                <Link
                  to={`/inbox/${m.id}`}
                  className="md-state-layer flex items-center gap-3 rounded-xl px-2 py-2.5"
                >
                  <SourceAvatar source={m.source.name} />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 truncate text-title-sm text-on-surface">{m.title}</span>
                      <span className="shrink-0 text-label-md tabular-nums text-on-surface-variant">
                        {timeAgo(m.created_at)}
                      </span>
                    </div>
                    <div className="mt-0.5 flex flex-wrap items-center gap-2 text-label-md text-on-surface-variant">
                      <span className="truncate">{m.source.name}</span>
                      {m.status === "unread" && <Badge variant="brand">{t("ov.newBadge")}</Badge>}
                      {m.priority === "critical" && <Badge variant="critical">{t("priority.critical")}</Badge>}
                      {m.priority === "high" && <Badge variant="high">{t("priority.high")}</Badge>}
                      <span className="shrink-0">{channelName}</span>
                    </div>
                  </div>
                </Link>
              </li>
            );
          })}
          {recentMessages.length === 0 && !recent.isLoading && (
            <li className="flex items-center gap-2 px-2 py-6 text-body-md text-on-surface-variant">
              <Activity className="size-4" aria-hidden="true" /> {t("ov.noActivity")}
            </li>
          )}
        </ul>
      </SectionCard>
    </PageBody>
  );
}

function StatusRow({
  icon,
  label,
  value,
  tone,
  hint,
}: {
  icon: React.ReactNode;
  label: string;
  value: string;
  tone: "good" | "wait" | "bad";
  hint?: string;
}) {
  const container =
    tone === "good"
      ? "bg-success-container text-on-success-container"
      : tone === "wait"
        ? "bg-warning-container text-on-warning-container"
        : "bg-error-container text-on-error-container";
  const badge = tone === "good" ? "success" : tone === "wait" ? "high" : "critical";
  return (
    <div className="flex items-center gap-3 py-2">
      <span className={cn("flex size-10 shrink-0 items-center justify-center rounded-full", container)}>
        {icon}
      </span>
      <div className="min-w-0 flex-1">
        <p className="text-title-sm text-on-surface">{label}</p>
        {hint ? <p className="mt-0.5 text-body-md text-on-surface-variant">{hint}</p> : null}
      </div>
      <Badge variant={badge} className="shrink-0">
        {value}
      </Badge>
    </div>
  );
}

function PushStatusLine({ capability }: { capability: ReturnType<typeof detectCapability> }) {
  const t = useT();
  const ok = capability.supported && capability.pushAvailable;
  return (
    <StatusRow
      icon={ok ? <Zap className="size-5" aria-hidden="true" /> : <BellOff className="size-5" aria-hidden="true" />}
      label="Web Push"
      value={ok ? t("ov.pushAvailable") : t("ov.pushLimited")}
      tone={ok ? "good" : "wait"}
      hint={capability.reasonKey ? t(`pushReason.${capability.reasonKey}` as TKey) : undefined}
    />
  );
}
