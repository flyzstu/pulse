import { createBrowserRouter, Navigate } from "react-router";
import { AppShell } from "@/components/layout/AppShell";
import { InboxPage } from "@/pages/inbox/InboxPage";
import { OverviewPage } from "@/pages/overview/OverviewPage";
import { SourcesPage } from "@/pages/sources/SourcesPage";
import { ChannelsPage } from "@/pages/channels/ChannelsPage";
import { DevicesPage } from "@/pages/devices/DevicesPage";
import { SettingsPage } from "@/pages/settings/SettingsPage";

export const router = createBrowserRouter([
  {
    path: "/",
    element: <AppShell />,
    children: [
      { index: true, element: <Navigate to="/inbox" replace /> },
      { path: "inbox", element: <InboxPage /> },
      { path: "inbox/:messageId", element: <InboxPage /> },
      { path: "overview", element: <OverviewPage /> },
      { path: "sources", element: <SourcesPage /> },
      { path: "channels", element: <ChannelsPage /> },
      { path: "devices", element: <DevicesPage /> },
      { path: "settings", element: <SettingsPage /> },
      { path: "*", element: <Navigate to="/inbox" replace /> },
    ],
  },
]);
