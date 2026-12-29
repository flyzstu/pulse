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
import { useStats, useTags } from "@/api/hooks";
import { useRealtime } from "@/websocket/client";
import { useInbox } from "@/stores/inbox";
import { useSession } from "@/stores/session";
import { useUi } from "@/stores/ui";
import { useT } from "@/i18n";
import { PulseLogo } from "@/components/navigation/PulseLogo";
import { ConfirmDialog, Tip } from "@/components/ui/primitives";

interface NavItem {
  to: string;
  label: string;
  icon: LucideIcon;
  badge?: number;
}

export function Sidebar({ collapsed, canToggle = true }: { collapsed: boolean; canToggle?: boolean }) {
  const t = useT();
  const toggle = useUi();
  const stats = useStats();
  const tags = useTags().data ?? [];
  const activeTag = useInbox((s) => s.tag);
  const setFilters = useInbox((s) => s.setFilters);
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
    if (path === "/inbox") {
      if (location.pathname !== "/inbox" && !location.pathname.startsWith("/inbox/")) return false;
      // The Inbox entry is active only when no special view is selected —
      // ?view=starred / ?view=archived highlight their own entries instead.
      const params = new URLSearchParams(location.search);
      const view = params.get("view");
      if (!query) return view !== "starred" && view !== "archived";
      return view === new URLSearchParams(query).get("view");
    }
    if (location.pathname !== path) return false;
    if (!query) return true;
    return location.search.includes(query);
  };

  const collapseLabel = collapsed ? t("conn.expandSidebar") : t("conn.collapseSidebar");

  return (
    <aside
      className={cn(
        "flex h-full shrink-0 flex-col bg-surface-low transition-[width] duration-200 motion-reduce:transition-none",
        collapsed ? "w-20" : "w-64",
      )}
    >
      <div className={cn("flex pb-2 pt-4", collapsed ? "flex-col items-center gap-1 px-2" : "items-center gap-2 px-4")}>
        <div className={cn("flex min-w-0 items-center gap-2.5", collapsed ? "justify-center" : "flex-1")}>
          <PulseLogo className="size-7 shrink-0" />
          {!collapsed && (
            <div className="min-w-0">
              <div className="truncate text-title-md text-on-surface">Pulse</div>
              <div className="truncate text-label-md text-on-surface-variant">{t("brand.tagline")}</div>
            </div>
          )}
        </div>
        {canToggle && (
          <Tip content={collapseLabel}>
            <button
              type="button"
              onClick={toggle.toggleSidebar}
              className="md-state-layer flex size-10 shrink-0 items-center justify-center rounded-full text-on-surface-variant"
              aria-label={collapseLabel}
            >
              {collapsed ? (
                <PanelLeftOpen className="size-5" aria-hidden="true" />
              ) : (
                <PanelLeftClose className="size-5" aria-hidden="true" />
              )}
            </button>
          </Tip>
        )}
      </div>

      <nav className={cn("flex-1 overflow-y-auto pb-2", collapsed ? "mt-1 px-1" : "mt-2 px-3")}>
        <NavGroup items={inbox} collapsed={collapsed} isActive={isActive} />
        {!collapsed && tags.length > 0 && (
          <div className="mt-3 px-2">
            <div className="mb-1.5 px-1 text-label-sm font-semibold uppercase tracking-wide text-on-surface-variant">
              {t("nav.tags")}
            </div>
            <div className="flex flex-wrap gap-1">
              {tags.slice(0, 16).map((item) => {
                const selected = activeTag === item.tag && location.pathname.startsWith("/inbox");
                return (
                  <button
                    key={item.tag}
                    type="button"
                    onClick={() => {
                      setFilters({ tag: selected ? "all" : item.tag });
                      if (!location.pathname.startsWith("/inbox")) {
                        void navigate("/inbox");
                      }
                    }}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs transition-colors",
                      selected
                        ? "border-primary bg-primary text-on-primary"
                        : "border-outline-variant bg-surface text-on-surface-variant hover:border-primary hover:text-on-surface",
                    )}
                  >
                    <span>#{item.tag}</span>
                    {item.unread > 0 && (
                      <span className={cn("text-[10px] tabular-nums", selected ? "text-on-primary/80" : "text-primary")}>
                        {item.unread}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          </div>
        )}
        <div className="mx-3 my-2 h-px bg-outline-variant/60" aria-hidden="true" />
        <NavGroup items={sections} collapsed={collapsed} isActive={isActive} />
      </nav>

      <div className={cn("flex gap-2 py-3", collapsed ? "flex-col items-center px-2" : "items-center px-3")}>
        <StatusPill status={status} collapsed={collapsed} />
        <Tip content={t("nav.logout")}>
          <button
            type="button"
            onClick={() => setConfirmLogout(true)}
            className="md-state-layer flex size-10 shrink-0 items-center justify-center rounded-full text-on-surface-variant hover:text-error"
            aria-label={t("nav.logout")}
          >
            <LogOut className="size-5" aria-hidden="true" />
          </button>
        </Tip>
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
    <ul className="space-y-1">
      {items.map((item) => {
        const active = isActive(item.to);
        const badge = item.badge !== undefined && item.badge > 0 ? (item.badge > 99 ? "99+" : item.badge) : null;

        if (collapsed) {
          return (
            <li key={item.to}>
              <NavLink
                to={item.to}
                title={item.label}
                className={cn(
                  "group flex min-h-[56px] flex-col items-center justify-center gap-1 px-0.5 py-1 text-label-md transition-colors duration-150",
                  active ? "text-on-secondary-container" : "text-on-surface-variant hover:text-on-surface",
                )}
                aria-current={active ? "page" : undefined}
              >
                <span
                  className={cn(
                    "md-state-layer relative flex h-8 w-14 shrink-0 items-center justify-center rounded-full transition-colors duration-200 motion-reduce:transition-none",
                    active ? "bg-secondary-container text-on-secondary-container" : "text-on-surface-variant",
                  )}
                >
                  <item.icon className="size-5" aria-hidden="true" />
                  {badge !== null && (
                    <span className="absolute -right-1 -top-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-label-sm leading-none text-on-primary tabular-nums">
                      {badge}
                    </span>
                  )}
                </span>
                <span className="max-w-full truncate">{item.label}</span>
              </NavLink>
            </li>
          );
        }

        return (
          <li key={item.to}>
            <NavLink
              to={item.to}
              className={cn(
                "md-state-layer flex min-h-11 items-center gap-3 rounded-full px-4 text-label-lg transition-colors duration-150",
                active
                  ? "bg-secondary-container font-semibold text-on-secondary-container"
                  : "text-on-surface-variant hover:text-on-surface",
              )}
              aria-current={active ? "page" : undefined}
            >
              <item.icon className="size-5 shrink-0" aria-hidden="true" />
              <span className="flex-1 truncate">{item.label}</span>
              {badge !== null && (
                <span className="min-w-5 rounded-full bg-primary px-1.5 text-center text-label-md leading-5 text-on-primary tabular-nums">
                  {badge}
                </span>
              )}
            </NavLink>
          </li>
        );
      })}
    </ul>
  );
}

function StatusPill({ status, collapsed }: { status: string; collapsed: boolean }) {
  const t = useT();
  const label =
    status === "connected" ? t("conn.live") : status === "connecting" ? t("conn.connecting") : t("conn.offline");
  const tone =
    status === "connected"
      ? "bg-success-container text-on-success-container"
      : status === "connecting"
        ? "bg-warning-container text-on-warning-container"
        : "bg-error-container text-on-error-container";

  if (collapsed) {
    return (
      <Tip content={label}>
        <span role="status" aria-label={label} className={cn("flex size-10 items-center justify-center rounded-full", tone)}>
          <span className="size-2 rounded-full bg-current" aria-hidden="true" />
        </span>
      </Tip>
    );
  }

  return (
    <span
      role="status"
      className={cn("inline-flex min-h-8 min-w-0 flex-1 items-center gap-2 rounded-full px-3 text-label-md", tone)}
    >
      <span className="size-2 shrink-0 rounded-full bg-current" aria-hidden="true" />
      <span className="truncate">{label}</span>
    </span>
  );
}

export function ConnectionDot({ status }: { status: string }) {
  const color = status === "connected" ? "bg-success" : status === "connecting" ? "bg-warning" : "bg-error";
  return (
    <span className="relative flex size-2 shrink-0">
      {status === "connected" && (
        <span className="absolute inline-flex size-full animate-ping rounded-full bg-success opacity-40" />
      )}
      <span className={cn("relative inline-flex size-2 rounded-full", color)} />
    </span>
  );
}
