import { NavLink } from "react-router";
import { Inbox, MonitorSmartphone, Settings, Tags, type LucideIcon } from "lucide-react";
import { cn } from "@/utils";
import { useStats } from "@/api/hooks";
import { useT } from "@/i18n";

interface Tab {
  to: string;
  label: string;
  icon: LucideIcon;
  badge?: number;
  end?: boolean;
}

/** Floating frosted-glass bottom navigation for <768px (iOS style). */
export function MobileTabBar() {
  const t = useT();
  const unread = useStats().data?.unread ?? 0;

  const tabs: Tab[] = [
    { to: "/inbox", label: t("nav.inbox"), icon: Inbox, badge: unread },
    { to: "/channels", label: t("ch.title"), icon: Tags },
    { to: "/devices", label: t("nav.devices"), icon: MonitorSmartphone },
    { to: "/settings", label: t("nav.settings"), icon: Settings },
  ];

  return (
    <nav className="pointer-events-none fixed inset-x-0 bottom-0 z-30 px-3 pb-[calc(env(safe-area-inset-bottom)+10px)]">
      <ul className="pointer-events-auto mx-auto grid max-w-md grid-cols-4 rounded-full border border-line/80 bg-surface/85 p-1.5 shadow-pop backdrop-blur-xl">
        {tabs.map((tab) => (
          <li key={tab.to}>
            <NavLink
              to={tab.to}
              end={tab.end}
              className={({ isActive }) =>
                cn(
                  "relative flex h-[48px] flex-col items-center justify-center gap-0.5 rounded-full text-[10.5px] font-medium transition-colors duration-150",
                  isActive
                    ? "bg-brand-soft text-brand font-semibold"
                    : "text-ink-tertiary hover:text-ink-secondary active:bg-active",
                )
              }
            >
              {() => (
                <>
                  <span className="relative">
                    <tab.icon className="size-[19px]" />
                    {tab.badge ? (
                      <span className="absolute -right-2.5 -top-1 min-w-4 rounded-full bg-danger px-1 text-center text-[9.5px] font-semibold leading-4 text-white">
                        {tab.badge > 99 ? "99+" : tab.badge}
                      </span>
                    ) : null}
                  </span>
                  <span>{tab.label}</span>
                </>
              )}
            </NavLink>
          </li>
        ))}
      </ul>
    </nav>
  );
}
