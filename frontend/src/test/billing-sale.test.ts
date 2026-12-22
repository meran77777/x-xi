import { describe, expect, it } from 'vitest';

import { DAY_MS, quoteSale, saleOf } from '@/lib/billing/sale';
import type { BillingAccount, BillingPlan } from '@/schemas/billing';

const GB = 1024 ** 3;
const NOW = 1_800_000_000_000;

const account: BillingAccount = {
  userId: 2,
  username: 'alice',
  billed: true,
  customSales: true,
  pricePerGB: 1000,
  pricePerDay: 100,
  debtLimit: 5000,
  balance: 10_000,
  sales: 0,
  payments: 0,
};
const plan: BillingPlan = { id: 1, name: 'm', days: 30, totalGB: 50, price: 8000, enabled: true };

// The figures follow TestSalesAreChargedToTheAdminsOwnAccount in internal/web/billing_test.go.
describe('sale preview', () => {
  it('prices a new client by its traffic and days', () => {
    const sale = saleOf(null, { totalGB: 10 * GB, expiryTime: -30 * DAY_MS }, NOW);
    expect(quoteSale(account, sale, undefined)).toEqual({ price: 13_000 });
  });

  it('charges an edit only for what it adds, counting an expired client from now', () => {
    const before = { totalGB: 10 * GB, expiryTime: NOW - 9 * DAY_MS };
    const after = { totalGB: 5 * GB, expiryTime: NOW + 5 * DAY_MS };
    expect(quoteSale(account, saleOf(before, after, NOW), undefined)).toEqual({ price: 500 });
    expect(
      quoteSale({ ...account, customSales: false }, saleOf(before, before, NOW), undefined),
    ).toEqual({ price: 0 });
  });

  it('names the reason why the server would refuse', () => {
    const open = saleOf(null, { totalGB: 0, expiryTime: -DAY_MS }, NOW);
    expect(quoteSale(account, open, undefined).problem).toBe('unlimitedRefused');
    expect(quoteSale({ ...account, customSales: false }, open, undefined).problem).toBe(
      'plansOnly',
    );
    expect(quoteSale(account, open, plan)).toEqual({ price: 8000 });
    expect(quoteSale(account, open, plan, 2)).toEqual({ price: 16_000, problem: 'insufficient' });
  });
});
