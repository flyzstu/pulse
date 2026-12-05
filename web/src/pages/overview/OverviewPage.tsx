import { useState } from "react";
import { Link } from "react-router";
import { Activity, ArrowRight, BellOff, CircleCheck, CircleDashed, Radio, Smartphone, Zap } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { SectionCard } from "@/components/ui/primitives";
import { Badge } from "@/components/ui/badge";
import { SourceAvatar } from "@/components/common/meta";
import { useChannels, useMessagesPage, useStats } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useT, type TKey } from "@/i18n";
import { isToday, timeAgo } from "@/utils";
import { detectCapability, isIOS } from "@/push/capability";

export function OverviewPage() {
  const t = useT();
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

  const statsTiles = [
    { label: t("ov.total"), value: stats.data?.total ?? 0 },
    { label: t("ov.today"), value: todayDisplay },
    { label: t("ov.unread"), value: stats.data?.unread ?? 0 },
    { label: t("ov.channelsCount"), value: channels.length },
  ];

  return (
    <PageBody wide>
      <PageHeader title={t("ov.title")} description={t("ov.desc")} />

      <div className="mt-4 grid grid-cols-2 gap-3 md:grid-cols-4">
        {statsTiles.map((s) => (
          <div key={s.label} className="rounded-xl border border-line bg-surface p-4 shadow-card">
            <div className="text-[22px] font-semibold tabular-nums leading-none text-ink">{s.value}</div>
            <div className="mt-1.5 text-sm text-ink-secondary">{s.label}</div>
          </div>
        ))}
      </div>

      <div className="mt-3 grid gap-3 md:grid-cols-2">
        <SectionCard title={t("ov.liveConnection")}>
          <div className="space-y-2.5">
            <StatusRow
              icon={<Radio className="size-4" />}
              label={t("ov.websocket")}
              value={status === "connected" ? t("ov.connected") : status === "connecting" ? t("conn.connecting") : t("conn.offline")}
              tone={status === "connected" ? "good" : status === "connecting" ? "wait" : "bad"}
              hint={status === "connected" ? t("ov.liveHint") : undefined}
            />
            <div className="border-t border-line pt-2.5">
              <PushStatusLine capability={capability} />
            </div>
          </div>
        </SectionCard>

        <SectionCard title="Web Push">
          <div className="space-y-2 text-base">
            <p className="text-ink-secondary">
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
            <ul className="space-y-1.5 text-ink-secondary">
              <li className="flex items-center gap-2">
                {capability.permission === "granted" ? (
                  <CircleCheck className="size-4 text-success" />
                ) : (
                  <CircleDashed className="size-4 text-ink-tertiary" />
                )}
                {t("ov.permissionLine", { s: t(`perm.${capability.permission}` as TKey) })}
              </li>
              <li className="flex items-center gap-2">
                {capability.permission === "granted" && capability.supported ? (
                  <CircleCheck className="size-4 text-success" />
                ) : (
                  <CircleDashed className="size-4 text-ink-tertiary" />
                )}
                {channels.length > 0 ? t("ov.channelsCount", { n: channels.length }) : t("ch.none")}
              </li>
              <li className="flex items-center gap-2">
                {isIOS() ? (
                  <>
                    <Smartphone className="size-4 text-ink-tertiary" />
                    {t("ov.iosHint")}
                  </>
                ) : (
                  <>
                    <CircleCheck className="size-4 text-success" />
                    {t("ov.desktopHint")}
                  </>
                )}
              </li>
            </ul>
            <Link to="/settings" className="inline-flex items-center gap-1 text-base font-medium text-brand hover:underline">
              {t("ov.manage")} <ArrowRight className="size-3.5" />
            </Link>
          </div>
        </SectionCard>
      </div>

      <SectionCard
        title={t("ov.recent")}
        className="mt-3"
        action={
          <Link to="/inbox" className="text-sm font-medium text-brand hover:underline">
            {t("ov.openInbox")}
          </Link>
        }
      >
        <ul>
          {recentMessages.map((m) => {
            const channelName = channels.find((c) => c.slug === m.channel)?.name ?? m.channel;
            return (
              <li key={m.id} className="border-b border-line/70 last:border-b-0">
                <Link to={`/inbox/${m.id}`} className="flex items-center gap-3 py-2.5 transition-colors hover:bg-hover">
                  <SourceAvatar source={m.source.name} />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 truncate text-base font-medium text-ink">{m.title}</span>
                      <span className="shrink-0 text-xs tabular-nums text-ink-tertiary">{timeAgo(m.created_at)}</span>
                    </div>
                    <div className="mt-0.5 flex items-center gap-2 text-xs text-ink-tertiary">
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
            <li className="flex items-center gap-2 py-6 text-base text-ink-tertiary">
              <Activity className="size-4" /> {t("ov.noActivity")}
            </li>
          )}
        </ul>
      </SectionCard>
    </PageBody>
  );
}

function StatusRow({ icon, label, value, tone, hint }: {
  icon: React.ReactNode;
  label: string;
  value: string;
  tone: "good" | "wait" | "bad";
  hint?: string;
}) {
  const color = tone === "good" ? "text-success" : tone === "wait" ? "text-warning" : "text-danger";
  return (
    <div className="flex items-start gap-2.5">
      <span className={`mt-0.5 ${color}`}>{icon}</span>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="text-base font-medium text-ink">{label}</span>
          <span className={`text-sm font-medium ${color}`}>{value}</span>
        </div>
        {hint ? <p className="mt-0.5 text-sm text-ink-tertiary">{hint}</p> : null}
      </div>
    </div>
  );
}

function PushStatusLine({ capability }: { capability: ReturnType<typeof detectCapability> }) {
  const t = useT();
  const ok = capability.supported && capability.pushAvailable;
  return (
    <StatusRow
      icon={ok ? <Zap className="size-4" /> : <BellOff className="size-4" />}
      label="Web Push"
      value={ok ? t("ov.pushAvailable") : t("ov.pushLimited")}
      tone={ok ? "good" : "wait"}
      hint={capability.reasonKey ? t(`pushReason.${capability.reasonKey}` as TKey) : undefined}
    />
  );
}
