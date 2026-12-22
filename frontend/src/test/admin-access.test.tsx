import type { ReactElement } from 'react';
import { matchRoutes } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';

import { can } from '@/lib/admin/access';
import { buildRoutes } from '@/routes';
import { PANEL_ROUTE_PATHS, visiblePanelRoutes } from '@/routes/panelRoutes';

describe('restricted admin', () => {
  afterEach(() => {
    delete window.X_UI_RESTRICTED_ADMIN;
  });

  it('gets only the client list, the finance page and the activity log, and is sent there from any other page', () => {
    window.X_UI_RESTRICTED_ADMIN = { username: 'alice', permissions: ['client.edit'] };
    expect(visiblePanelRoutes().map((r) => r.path)).toEqual(['/clients', '/billing', '/audit']);
    window.X_UI_RESTRICTED_ADMIN = { username: 'alice', permissions: ['client.edit', 'shop.bots'] };
    expect(visiblePanelRoutes().map((r) => r.path)).toContain('/shop');
    for (const path of ['/', '/settings']) {
      const element = matchRoutes(buildRoutes(), path)?.at(-1)?.route.element;
      expect((element as ReactElement<{ to?: string }>).props.to).toBe('/clients');
    }
    expect(can('client.edit')).toBe(true);
    expect(can('client.delete')).toBe(false);
  });

  it('does not limit the main admin', () => {
    expect(visiblePanelRoutes().map((r) => r.path)).toEqual(PANEL_ROUTE_PATHS);
    expect(can('client.delete')).toBe(true);
  });
});
