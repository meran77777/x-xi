import type { BillingAccount, BillingPlan } from '@/schemas/billing';

export const UNLIMITED = -1;
const GB = 1024 ** 3;
export const DAY_MS = 86_400_000;

interface Limits {
  totalGB: number;
  expiryTime: number;
}

export interface Sale {
  bytes: number;
  duration: number;
}

function timeLeft(expiry: number, now: number): number {
  if (expiry === 0) return UNLIMITED;
  return expiry < 0 ? -expiry : Math.max(expiry - now, 0);
}

function added(before: number, after: number): number {
  if (before === UNLIMITED) return 0;
  return after === UNLIMITED ? UNLIMITED : Math.max(after - before, 0);
}

// saleOf previews what the server will charge for; the server decides on its own.
export function saleOf(before: Limits | null, after: Limits, now: number): Sale {
  const quota = (limits: Limits | null) => (limits ? limits.totalGB || UNLIMITED : 0);
  const time = (limits: Limits | null) => (limits ? timeLeft(limits.expiryTime, now) : 0);
  return {
    bytes: added(quota(before), quota(after)),
    duration: added(time(before), time(after)),
  };
}

export type SaleProblem = 'plansOnly' | 'unlimitedRefused' | 'insufficient';

export interface Quote {
  price: number;
  problem?: SaleProblem;
}

function prorated(rate: number, amount: number, unit: number): number {
  if (rate === 0 || amount === 0) return 0;
  const whole = BigInt(unit);
  return Number((BigInt(rate) * BigInt(Math.round(amount)) + whole - 1n) / whole);
}

export function quoteSale(
  account: BillingAccount,
  sale: Sale,
  plan: BillingPlan | undefined,
  count = 1,
): Quote {
  if (sale.bytes === 0 && sale.duration === 0) return { price: 0 };
  let price = plan?.price ?? 0;
  if (!plan) {
    if (!account.customSales) return { price: 0, problem: 'plansOnly' };
    if (
      (sale.bytes === UNLIMITED && account.pricePerGB > 0) ||
      (sale.duration === UNLIMITED && account.pricePerDay > 0)
    ) {
      return { price: 0, problem: 'unlimitedRefused' };
    }
    price =
      prorated(account.pricePerGB, sale.bytes, GB) +
      prorated(account.pricePerDay, sale.duration, DAY_MS);
  }
  price *= count;
  const short = price > 0 && price > account.balance + account.debtLimit;
  return short ? { price, problem: 'insufficient' } : { price };
}
