import { NavLink } from "react-router";
import { Activity, Inbox, MonitorSmartphone, Settings, Tags, type LucideIcon } from "lucide-react";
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

/** Compact MD3 navigation bar (iOS-tuned) for <768px. */
export function MobileTabBar() {
  const t = useT();
  const unread = useStats().data?.unread ?? 0;

  const tabs: Tab[] = [
    { to: "/inbox", label: t("nav.inbox"), icon: Inbox, badge: unread },
    { to: "/overview", label: t("nav.overview"), icon: Activity },
    { to: "/channels", label: t("ch.title"), icon: Tags },
    { to: "/devices", label: t("nav.devices"), icon: MonitorSmartphone },
    { to: "/settings", label: t("nav.settings"), icon: Settings },
  ];

  return (
    <nav className="fixed inset-x-0 bottom-0 z-30 bg-surface-container pb-safe">
      <ul className="grid grid-cols-5">
        {tabs.map((tab) => (
          <li key={tab.to}>
            <NavLink to={tab.to} end={tab.end} className="block">
              {({ isActive }) => (
                <span className="flex min-h-[60px] flex-col items-center justify-center gap-1 px-0.5 py-1">
                  <span
                    className={cn(
                      "md-state-layer flex h-[30px] w-12 items-center justify-center rounded-full transition-colors duration-200 motion-reduce:transition-none",
                      isActive
                        ? "bg-secondary-container text-on-secondary-container"
                        : "text-on-surface-variant",
                    )}
                  >
                    <span className="relative inline-flex">
                      <tab.icon className="size-[22px]" aria-hidden="true" />
                      {tab.badge ? (
                        <span className="absolute -right-2 -top-1.5 flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-error px-1 text-label-sm leading-none text-on-error tabular-nums">
                          {tab.badge > 99 ? "99+" : tab.badge}
                        </span>
                      ) : null}
                    </span>
                  </span>
                  <span
                    className={cn(
                      "max-w-full truncate text-label-md",
                      isActive ? "font-semibold text-on-surface" : "text-on-surface-variant",
                    )}
                  >
                    {tab.label}
                  </span>
                </span>
              )}
            </NavLink>
          </li>
        ))}
      </ul>
    </nav>
  );
}
