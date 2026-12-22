export const keys = {
  admins: {
    root: () => ['admins'] as const,
    list: () => ['admins', 'list'] as const,
  },
  audit: {
    list: (params: object) => ['audit', 'list', params] as const,
  },
  billing: {
    root: () => ['billing'] as const,
    account: () => ['billing', 'account'] as const,
    accounts: () => ['billing', 'accounts'] as const,
    plans: () => ['billing', 'plans'] as const,
    transactions: (params: object) => ['billing', 'transactions', params] as const,
  },
  shop: {
    root: () => ['shop'] as const,
    bots: () => ['shop', 'bots'] as const,
    part: (bot: number, part: string, params: object = {}) => ['shop', bot, part, params] as const,
  },
  server: {
    status: () => ['server', 'status'] as const,
    networkInterfaces: () => ['server', 'networkInterfaces'] as const,
    fail2banStatus: () => ['server', 'fail2banStatus'] as const,
  },
  nodes: {
    root: () => ['nodes'] as const,
    list: () => ['nodes', 'list'] as const,
    overview: () => ['nodes', 'overview'] as const,
    routing: () => ['nodes', 'routing'] as const,
  },
  hosts: {
    root: () => ['hosts'] as const,
    list: () => ['hosts', 'list'] as const,
    raw: () => ['hosts', 'raw'] as const,
    byInbound: (inboundId: number) => ['hosts', 'byInbound', inboundId] as const,
    tags: () => ['hosts', 'tags'] as const,
  },
  subBalancers: {
    root: () => ['sub-balancers'] as const,
    list: () => ['sub-balancers', 'list'] as const,
  },
  settings: {
    root: () => ['settings'] as const,
    all: () => ['settings', 'all'] as const,
    defaults: () => ['settings', 'defaults'] as const,
    factoryDefaults: () => ['settings', 'factoryDefaults'] as const,
  },
  inbounds: {
    root: () => ['inbounds'] as const,
    slim: () => ['inbounds', 'slim'] as const,
    summary: () => ['inbounds', 'summary'] as const,
    badges: () => ['inbounds', 'badge'] as const,
    badgeCategory: (id: number, category: string) => ['inbounds', 'badge', id, category] as const,
    badge: (id: number, category: string, page: number, revision: string) =>
      ['inbounds', 'badge', id, category, page, revision] as const,
    options: () => ['inbounds', 'options'] as const,
    amneziawgKernelReadiness: () => ['inbounds', 'amneziawgKernelReadiness'] as const,
  },
  // Outside the inbounds root and keyed by the inbound's own fields: an edit of the inbound
  // asks again, an unrelated inbound broadcast does not redraw CIDR Host addresses.
  mixedLinks: {
    byInbound: (id: number, revision: string) => ['mixedLinks', id, revision] as const,
  },
  clients: {
    root: () => ['clients'] as const,
    subLinks: (selection: { email: string; id: number }[]) =>
      ['clients', 'subLinks', selection] as const,
    list: (params: unknown) => ['clients', 'list', params] as const,
    all: () => ['clients', 'all'] as const,
    userSuggestions: (search: string | null) => ['clients', 'userSuggestions', search] as const,
    onlines: () => ['clients', 'onlines'] as const,
    onlinesByGuid: () => ['clients', 'onlinesByGuid'] as const,
    activeInbounds: () => ['clients', 'activeInbounds'] as const,
    lastOnline: () => ['clients', 'lastOnline'] as const,
    groups: () => ['clients', 'groups'] as const,
    usageHistory: (email: string) => ['clients', 'usageHistory', email] as const,
  },
  xray: {
    root: () => ['xray'] as const,
    config: () => ['xray', 'config'] as const,
    outboundsTraffic: () => ['xray', 'outboundsTraffic'] as const,
    openvpnStatus: () => ['xray', 'openvpnStatus'] as const,
    masterRouting: () => ['xray', 'masterRouting'] as const,
    geodata: {
      root: () => ['xray', 'geodata'] as const,
      files: () => ['xray', 'geodata', 'files'] as const,
      categories: (file: string, query: string) =>
        ['xray', 'geodata', 'categories', file, query] as const,
      entries: (file: string, code: string, query: string, offset: number, limit: number) =>
        ['xray', 'geodata', 'entries', file, code, query, offset, limit] as const,
    },
  },
} as const;
