import { NavLink } from "react-router";
import { Inbox, MonitorSmartphone, Plug, Settings, Tags, type LucideIcon } from "lucide-react";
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

/** Fixed bottom navigation for <768px. */
export function MobileTabBar() {
  const t = useT();
  const unread = useStats().data?.unread ?? 0;

  const tabs: Tab[] = [
    { to: "/inbox", label: t("nav.inbox"), icon: Inbox, badge: unread, end: true },
    { to: "/sources", label: t("nav.sources"), icon: Plug },
    { to: "/channels", label: t("ch.title"), icon: Tags },
    { to: "/devices", label: t("nav.devices"), icon: MonitorSmartphone },
    { to: "/settings", label: t("nav.settings"), icon: Settings },
  ];

  return (
    <nav className="fixed inset-x-0 bottom-0 z-30 border-t border-line bg-surface/92 pb-safe-nav backdrop-blur-md">
      <ul className="mx-auto flex max-w-lg">
        {tabs.map((tab) => (
          <li key={tab.to} className="flex-1">
            <NavLink
              to={tab.to}
              end={tab.end}
              className={({ isActive }) =>
                cn(
                  "relative mx-0.5 my-1 flex h-[46px] flex-col items-center justify-center gap-0.5 rounded-lg text-[10px] font-medium transition-colors duration-150",
                  isActive ? "text-brand" : "text-ink-tertiary hover:text-ink-secondary active:bg-active",
                )
              }
            >
              {({ isActive }) => (
                <>
                  <span className="relative">
                    <tab.icon className="size-[20px]" />
                    {tab.badge ? (
                      <span className="absolute -right-2.5 -top-1 min-w-4 rounded-full bg-danger px-1 text-center text-[9.5px] font-semibold leading-4 text-white">
                        {tab.badge > 99 ? "99+" : tab.badge}
                      </span>
                    ) : null}
                  </span>
                  <span className={cn(isActive && "font-semibold")}>{tab.label}</span>
                </>
              )}
            </NavLink>
          </li>
        ))}
      </ul>
    </nav>
  );
}
