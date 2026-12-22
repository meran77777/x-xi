import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { ZodType } from 'zod';

import { keys } from '@/api/queryKeys';
import {
  ShopBotListSchema,
  ShopCustomerPageSchema,
  ShopDiscountListSchema,
  ShopOrderPageSchema,
  ShopPaymentPageSchema,
  ShopPlanListSchema,
  ShopReportSchema,
  ShopWalletPageSchema,
  type ShopBotSettings,
} from '@/schemas/shop';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const BASE = '/panel/api/shop/bots';
const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;
// A customer pays and an operator approves in Telegram, so an open page follows along.
const LIVE = { staleTime: 0, refetchInterval: 15_000 } as const;

async function fetchShop<T>(path: string, schema: ZodType<T>, params?: object): Promise<T> {
  const msg = await HttpUtil.get(BASE + path, params, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to load the shop');
  const obj = parseMsg(msg, schema, `shop${path}`, { strict: true }).obj;
  if (obj === null) throw new Error('Failed to load the shop');
  return obj;
}

export interface ShopFilter {
  page: number;
  pageSize: number;
  status?: string;
  search?: string;
  customerId?: number;
}

export function useShopBots() {
  return useQuery({
    queryKey: keys.shop.bots(),
    queryFn: () => fetchShop('', ShopBotListSchema),
    ...LIVE,
  });
}

export function useShopReport(bot: number) {
  return useQuery({
    queryKey: keys.shop.part(bot, 'report'),
    queryFn: () => fetchShop(`/${bot}/report`, ShopReportSchema),
    ...LIVE,
  });
}

export function useShopPlans(bot: number) {
  return useQuery({
    queryKey: keys.shop.part(bot, 'plans'),
    queryFn: () => fetchShop(`/${bot}/plans`, ShopPlanListSchema),
    staleTime: 0,
  });
}

export function useShopDiscounts(bot: number) {
  return useQuery({
    queryKey: keys.shop.part(bot, 'discounts'),
    queryFn: () => fetchShop(`/${bot}/discounts`, ShopDiscountListSchema),
    staleTime: 0,
  });
}

const PAGES = {
  orders: ShopOrderPageSchema,
  payments: ShopPaymentPageSchema,
  customers: ShopCustomerPageSchema,
  wallet: ShopWalletPageSchema,
};

export function useShopPage<K extends keyof typeof PAGES>(
  bot: number,
  part: K,
  filter: ShopFilter,
) {
  return useQuery({
    queryKey: keys.shop.part(bot, part, filter),
    queryFn: () =>
      fetchShop(
        `/${bot}/${part}`,
        PAGES[part] as unknown as ZodType<ReturnType<(typeof PAGES)[K]['parse']>>,
        filter,
      ),
    placeholderData: keepPreviousData,
    ...LIVE,
  });
}

export function shopReceiptUrl(bot: number, payment: number): string {
  return `${window.X_UI_BASE_PATH ?? '/'}panel/api/shop/bots/${bot}/payments/receipt/${payment}`;
}

/** Every change of the shop: a path under the bots and its body. */
export function useShopChange() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ path, body }: { path: string; body?: object }) =>
      HttpUtil.post(BASE + path, body ?? {}, JSON_HEADERS),
    onSuccess: (msg) => {
      if (msg?.success) void queryClient.invalidateQueries({ queryKey: keys.shop.root() });
    },
  });
}

export function saveBotPath(bot: ShopBotSettings): string {
  return bot.id ? `/update/${bot.id}` : '/add';
}
