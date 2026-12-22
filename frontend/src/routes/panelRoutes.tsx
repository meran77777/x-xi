import { lazy } from 'react';
import type { ComponentType } from 'react';
import {
  ApiOutlined,
  AuditOutlined,
  ClusterOutlined,
  DashboardOutlined,
  ExportOutlined,
  GlobalOutlined,
  ImportOutlined,
  SettingOutlined,
  SwapOutlined,
  TagsOutlined,
  TeamOutlined,
  ShopOutlined,
  ToolOutlined,
  UserSwitchOutlined,
  WalletOutlined,
} from '@ant-design/icons';

import { can, isRestrictedAdmin, type AdminPermission } from '@/lib/admin/access';

const IndexPage = lazy(() => import('@/pages/index/IndexPage'));
const InboundsPage = lazy(() => import('@/pages/inbounds/InboundsPage'));
const ClientsPage = lazy(() => import('@/pages/clients/ClientsPage'));
const GroupsPage = lazy(() => import('@/pages/groups/GroupsPage'));
const NodesPage = lazy(() => import('@/pages/nodes/NodesPage'));
const HostsPage = lazy(() => import('@/pages/hosts/HostsPage'));
const SettingsPage = lazy(() => import('@/pages/settings/SettingsPage'));
const XrayPage = lazy(() => import('@/pages/xray/XrayPage'));
const AdminsPage = lazy(() => import('@/pages/admins/AdminsPage'));
const BillingPage = lazy(() => import('@/pages/billing/BillingPage'));
const ShopPage = lazy(() => import('@/pages/shop/ShopPage'));
const AuditPage = lazy(() => import('@/pages/audit/AuditPage'));
const ApiDocsPage = lazy(() => import('@/pages/api-docs/ApiDocsPage'));

export interface PanelRoute {
  path: string;
  titleKey: string;
  icon: ComponentType;
  component: ComponentType;
  // Restricted admins reach only the pages that set this.
  forAllAdmins?: boolean;
  permission?: AdminPermission;
}

// The router, the sidebar, the page titles and the command palette all read this list, so a
// page cannot go missing from one of them.
export const PANEL_ROUTES: PanelRoute[] = [
  {
    path: '/',
    titleKey: 'menu.dashboard',
    icon: DashboardOutlined,
    component: IndexPage,
  },
  {
    path: '/inbounds',
    titleKey: 'menu.inbounds',
    icon: ImportOutlined,
    component: InboundsPage,
  },
  {
    path: '/clients',
    titleKey: 'menu.clients',
    icon: TeamOutlined,
    component: ClientsPage,
    forAllAdmins: true,
  },
  {
    path: '/groups',
    titleKey: 'menu.groups',
    icon: TagsOutlined,
    component: GroupsPage,
  },
  {
    path: '/nodes',
    titleKey: 'menu.nodes',
    icon: ClusterOutlined,
    component: NodesPage,
  },
  {
    path: '/hosts',
    titleKey: 'menu.hosts',
    icon: GlobalOutlined,
    component: HostsPage,
  },
  {
    path: '/outbound',
    titleKey: 'menu.outbounds',
    icon: ExportOutlined,
    component: XrayPage,
  },
  {
    path: '/routing',
    titleKey: 'menu.routing',
    icon: SwapOutlined,
    component: XrayPage,
  },
  {
    path: '/settings',
    titleKey: 'menu.settings',
    icon: SettingOutlined,
    component: SettingsPage,
  },
  {
    path: '/xray',
    titleKey: 'menu.xray',
    icon: ToolOutlined,
    component: XrayPage,
  },
  {
    path: '/admins',
    titleKey: 'menu.admins',
    icon: UserSwitchOutlined,
    component: AdminsPage,
  },
  {
    path: '/billing',
    titleKey: 'menu.billing',
    icon: WalletOutlined,
    component: BillingPage,
    forAllAdmins: true,
  },
  {
    path: '/shop',
    titleKey: 'menu.shop',
    icon: ShopOutlined,
    component: ShopPage,
    forAllAdmins: true,
    permission: 'shop.bots',
  },
  {
    path: '/audit',
    titleKey: 'menu.audit',
    icon: AuditOutlined,
    component: AuditPage,
    forAllAdmins: true,
  },
  {
    path: '/api-docs',
    titleKey: 'menu.apiDocs',
    icon: ApiOutlined,
    component: ApiDocsPage,
  },
];

export const RESTRICTED_HOME = '/clients';

export function visiblePanelRoutes(): PanelRoute[] {
  if (!isRestrictedAdmin()) return PANEL_ROUTES;
  return PANEL_ROUTES.filter((r) => r.forAllAdmins && (!r.permission || can(r.permission)));
}

export const PANEL_ROUTE_PATHS = PANEL_ROUTES.map((route) => route.path);

export const XRAY_ROUTE_PATHS = new Set(
  PANEL_ROUTES.filter((route) => route.component === XrayPage).map((route) => route.path),
);

export const PANEL_TITLE_KEYS: Record<string, string> = Object.fromEntries(
  PANEL_ROUTES.map((route) => [route.path, route.titleKey]),
);
