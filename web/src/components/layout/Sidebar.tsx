import { useState } from "react";
import { NavLink, useLocation, useNavigate } from "react-router";
import {
  Activity,
  Archive,
  Inbox,
  LogOut,
  MonitorSmartphone,
  Settings,
  Star,
  Tags,
  PanelLeftClose,
  PanelLeftOpen,
  type LucideIcon,
} from "lucide-react";
import { cn } from "@/utils";
import { useStats } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useSession } from "@/stores/session";
import { useUi } from "@/stores/ui";
import { useT } from "@/i18n";
import { PulseLogo } from "@/components/navigation/PulseLogo";
import { ConfirmDialog } from "@/components/ui/primitives";

interface NavItem {
  to: string;
  label: string;
  icon: LucideIcon;
  badge?: number;
}

export function Sidebar({ collapsed }: { collapsed: boolean }) {
  const t = useT();
  const toggle = useUi();
  const stats = useStats();
  const status = useRealtime((s) => s.status);
  const unread = stats.data?.unread ?? 0;
  const location = useLocation();
  const navigate = useNavigate();
  const logout = useSession((s) => s.logout);
  const [confirmLogout, setConfirmLogout] = useState(false);

  const inbox: NavItem[] = [
    { to: "/inbox", label: t("nav.inbox"), icon: Inbox, badge: unread },
    { to: "/inbox?view=starred", label: t("nav.starred"), icon: Star },
    { to: "/inbox?view=archived", label: t("nav.archived"), icon: Archive },
  ];
  const sections: NavItem[] = [
    { to: "/overview", label: t("nav.overview"), icon: Activity },
    { to: "/channels", label: t("ch.title"), icon: Tags },
    { to: "/devices", label: t("nav.devices"), icon: MonitorSmartphone },
    { to: "/settings", label: t("nav.settings"), icon: Settings },
  ];

  const isActive = (to: string) => {
    const [path, query] = to.split("?");
    if (location.pathname !== path) return false;
    if (path === "/inbox") {
      // The Inbox entry is active only when no special view is selected —
      // ?view=starred / ?view=archived highlight their own entries instead.
      const params = new URLSearchParams(location.search);
      const view = params.get("view");
      if (view === "starred" || view === "archived") return !query;
      return !query || params.get("view") === new URLSearchParams(query).get("view");
    }
    if (!query) return true;
    return location.search.includes(query);
  };

  return (
    <aside
      className={cn(
        "relative flex h-full shrink-0 flex-col border-r border-line bg-surface transition-[width] duration-200",
        collapsed ? "w-[64px]" : "w-[220px]",
      )}
    >
      <div className={cn("flex items-center gap-2.5 px-4 pb-2 pt-5", collapsed && "justify-center px-0")}>
        <PulseLogo className="size-7 shrink-0" />
        {!collapsed && (
          <div className="min-w-0">
            <div className="text-lg font-semibold leading-tight text-ink">Pulse</div>
            <div className="text-xs leading-tight text-ink-tertiary">{t("brand.tagline")}</div>
          </div>
        )}
      </div>

      <nav className="mt-2 flex-1 overflow-y-auto px-2 pb-2">
        <NavGroup items={inbox} collapsed={collapsed} isActive={isActive} />
        <div className="mx-2.5 my-2 border-t border-line" />
        <NavGroup items={sections} collapsed={collapsed} isActive={isActive} />
      </nav>

      <div className={cn("flex items-center gap-2 border-t border-line px-3 py-3", collapsed && "flex-col")}>
        <ConnectionDot status={status} />
        {!collapsed && (
          <div className="min-w-0 flex-1">
            <div className="text-sm font-medium text-ink-secondary">
              {status === "connected"
                ? t("conn.live")
                : status === "connecting"
                  ? t("conn.connecting")
                  : t("conn.offline")}
            </div>
            {unread > 0 && <div className="text-xs text-ink-tertiary">{t("conn.unreadCount", { n: unread })}</div>}
          </div>
        )}
        <button
          onClick={() => setConfirmLogout(true)}
          className="rounded-md p-1.5 text-ink-tertiary hover:bg-hover hover:text-danger"
          aria-label={t("nav.logout")}
          title={t("nav.logout")}
        >
          <LogOut className="size-4" />
        </button>
        <button
          onClick={toggle.toggleSidebar}
          className={cn(
            "rounded-md p-1.5 text-ink-tertiary hover:bg-hover hover:text-ink",
            collapsed && "absolute -right-3 top-[68px] z-10 border border-line bg-surface-raised shadow-card",
          )}
          aria-label={collapsed ? t("conn.expandSidebar") : t("conn.collapseSidebar")}
          title={collapsed ? t("conn.expandSidebar") : t("conn.collapseSidebar")}
        >
          {collapsed ? <PanelLeftOpen className="size-4" /> : <PanelLeftClose className="size-4" />}
        </button>
      </div>

      <ConfirmDialog
        open={confirmLogout}
        onOpenChange={setConfirmLogout}
        title={t("auth.logoutTitle")}
        description={t("auth.logoutDesc")}
        confirmLabel={t("nav.logout")}
        destructive
        onConfirm={() => {
          setConfirmLogout(false);
          void logout().then(() => navigate("/", { replace: true }));
        }}
      />
    </aside>
  );
}

// Local UI collapse preference lives in stores/ui.ts.

function NavGroup({
  items,
  collapsed,
  isActive,
}: {
  items: NavItem[];
  collapsed: boolean;
  isActive: (to: string) => boolean;
}) {
  return (
    <ul className="space-y-0.5">
      {items.map((item) => {
        const active = isActive(item.to);
        return (
          <li key={item.to}>
            <NavLink
              to={item.to}
              title={collapsed ? item.label : undefined}
              className={cn(
                "group flex h-8 items-center gap-2.5 rounded-md px-2.5 text-base font-medium transition-colors duration-150",
                collapsed && "justify-center px-0",
                active ? "bg-brand-soft text-brand" : "text-ink-secondary hover:bg-hover hover:text-ink",
              )}
              aria-current={active ? "page" : undefined}
            >
              <item.icon className="size-4 shrink-0" />
              {!collapsed && <span className="flex-1 truncate">{item.label}</span>}
              {!collapsed && item.badge !== undefined && item.badge > 0 && (
                <span
                  className={cn(
                    "min-w-5 rounded-full px-1.5 text-center text-xs font-semibold tabular-nums",
                    active ? "bg-brand text-white" : "bg-surface-muted text-ink-secondary",
                  )}
                >
                  {item.badge}
                </span>
              )}
              {collapsed && item.badge !== undefined && item.badge > 0 && (
                <span className="absolute ml-5 mt-[-14px] size-1.5 rounded-full bg-brand" aria-hidden />
              )}
            </NavLink>
          </li>
        );
      })}
    </ul>
  );
}

export function ConnectionDot({ status }: { status: string }) {
  const color =
    status === "connected" ? "bg-success" : status === "connecting" ? "bg-warning" : "bg-danger";
  return (
    <span className="relative flex size-2 shrink-0">
      {status === "connected" && (
        <span className="absolute inline-flex size-full animate-ping rounded-full bg-success opacity-40" />
      )}
      <span className={cn("relative inline-flex size-2 rounded-full", color)} />
    </span>
  );
}
