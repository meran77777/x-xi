import { Suspense } from 'react';
import { createBrowserRouter, Navigate, type RouteObject } from 'react-router';
import { Spin } from 'antd';

import { isRestrictedAdmin } from '@/lib/admin/access';
import PanelLayout from '@/layouts/PanelLayout';
import { RESTRICTED_HOME, visiblePanelRoutes } from '@/routes/panelRoutes';

function withSuspense(node: React.ReactNode) {
  return (
    <Suspense
      fallback={
        <div
          style={{
            display: 'flex',
            justifyContent: 'center',
            alignItems: 'center',
            minHeight: '60vh',
          }}
        >
          <Spin size="large" />
        </div>
      }
    >
      {node}
    </Suspense>
  );
}

export function buildRoutes(): RouteObject[] {
  const children: RouteObject[] = visiblePanelRoutes().map((route) => {
    const element = withSuspense(<route.component />);
    return route.path === '/' ? { index: true, element } : { path: route.path.slice(1), element };
  });
  if (isRestrictedAdmin()) {
    const home = <Navigate to={RESTRICTED_HOME} replace />;
    // At the root the layout route outranks a splat, so the index needs its own entry.
    children.push({ index: true, element: home }, { path: '*', element: home });
  }
  return [{ path: '/', element: <PanelLayout />, children }];
}

export const routes = buildRoutes();

function computeBasename() {
  const raw = (typeof window !== 'undefined' && window.X_UI_BASE_PATH) || '/';
  const trimmed = raw.replace(/\/+$/, '');
  return `${trimmed}/panel`;
}

export const router = createBrowserRouter(routes, {
  basename: computeBasename(),
});
