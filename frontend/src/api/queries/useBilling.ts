import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { ZodType } from 'zod';

import { keys } from '@/api/queryKeys';
import { isRestrictedAdmin } from '@/lib/admin/access';
import {
  BillingAccountListSchema,
  BillingAccountSchema,
  BillingPlanListSchema,
  BillingTransactionPageSchema,
  type BillingPlan,
} from '@/schemas/billing';
import { BulkAdjustResultSchema } from '@/schemas/client';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const JSON_HEADERS = {
  headers: { 'Content-Type': 'application/json' },
} as const;

async function fetchBilling<T>(path: string, schema: ZodType<T>, params?: object): Promise<T> {
  const msg = await HttpUtil.get(`/panel/api/billing/${path}`, params, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to load billing data');
  const obj = parseMsg(msg, schema, `billing/${path}`, { strict: true }).obj;
  if (obj === null) throw new Error('Failed to load billing data');
  return obj;
}

export interface TransactionFilter {
  page: number;
  pageSize: number;
  userId: number;
  kind: string;
  search: string;
}

// The main admin has no account: it sells without a price.
export function useOwnBillingAccount() {
  return useQuery({
    queryKey: keys.billing.account(),
    queryFn: () => fetchBilling('account', BillingAccountSchema),
    enabled: isRestrictedAdmin(),
    staleTime: 0,
  });
}

export function useBillingAccounts(enabled = true) {
  return useQuery({
    queryKey: keys.billing.accounts(),
    queryFn: () => fetchBilling('accounts', BillingAccountListSchema),
    enabled,
    staleTime: 0,
  });
}

export function useBillingPlans() {
  return useQuery({
    queryKey: keys.billing.plans(),
    queryFn: () => fetchBilling('plans', BillingPlanListSchema),
    staleTime: 0,
  });
}

export function useBillingTransactions(filter: TransactionFilter) {
  return useQuery({
    queryKey: keys.billing.transactions(filter),
    queryFn: () => fetchBilling('transactions', BillingTransactionPageSchema, filter),
    placeholderData: keepPreviousData,
    staleTime: 0,
  });
}

export interface AccountPrices {
  billed: boolean;
  customSales: boolean;
  pricePerGB: number;
  pricePerDay: number;
  debtLimit: number;
}

export interface BillingEntry {
  kind: 'payment' | 'adjustment';
  amount: number;
  note: string;
}

export interface RenewPayload {
  emails: string[];
  planId: number;
  addDays: number;
  addGB: number;
}

export function useBillingMutations() {
  const queryClient = useQueryClient();
  const refresh = (msg: { success?: boolean }) => {
    if (msg?.success) void queryClient.invalidateQueries({ queryKey: keys.billing.root() });
  };
  const savePrices = useMutation({
    mutationFn: ({ userId, prices }: { userId: number; prices: AccountPrices }) =>
      HttpUtil.post(`/panel/api/billing/accounts/${userId}`, prices, JSON_HEADERS),
    onSuccess: refresh,
  });
  const addEntry = useMutation({
    mutationFn: ({ userId, entry }: { userId: number; entry: BillingEntry }) =>
      HttpUtil.post(`/panel/api/billing/accounts/${userId}/entry`, entry, JSON_HEADERS),
    onSuccess: refresh,
  });
  const savePlan = useMutation({
    mutationFn: ({ id, ...plan }: BillingPlan) =>
      HttpUtil.post(
        id ? `/panel/api/billing/plans/update/${id}` : '/panel/api/billing/plans/add',
        plan,
        JSON_HEADERS,
      ),
    onSuccess: refresh,
  });
  const removePlan = useMutation({
    mutationFn: (id: number) => HttpUtil.post(`/panel/api/billing/plans/del/${id}`),
    onSuccess: refresh,
  });
  const renew = useMutation({
    mutationFn: async (payload: RenewPayload) => {
      const raw = await HttpUtil.post('/panel/api/clients/renew', payload, JSON_HEADERS);
      return parseMsg(raw, BulkAdjustResultSchema, 'clients/renew');
    },
    onSuccess: (msg) => {
      refresh(msg);
      if (msg?.success) void queryClient.invalidateQueries({ queryKey: keys.clients.root() });
    },
  });
  return { savePrices, addEntry, savePlan, removePlan, renew };
}
