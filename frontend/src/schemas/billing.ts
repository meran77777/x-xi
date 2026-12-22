import { z } from 'zod';

export const BillingAccountSchema = z.object({
  userId: z.number(),
  username: z.string(),
  billed: z.boolean(),
  customSales: z.boolean(),
  pricePerGB: z.number(),
  pricePerDay: z.number(),
  debtLimit: z.number(),
  balance: z.number(),
  sales: z.number(),
  payments: z.number(),
});
export const BillingAccountListSchema = z.array(BillingAccountSchema);
export type BillingAccount = z.infer<typeof BillingAccountSchema>;

export const BillingPlanSchema = z.object({
  id: z.number(),
  name: z.string(),
  days: z.number(),
  totalGB: z.number(),
  price: z.number(),
  enabled: z.boolean(),
});
export const BillingPlanListSchema = z.array(BillingPlanSchema);
export type BillingPlan = z.infer<typeof BillingPlanSchema>;

export const BillingTransactionSchema = z.object({
  id: z.number(),
  at: z.number(),
  userId: z.number(),
  username: z.string(),
  kind: z.string(),
  amount: z.number(),
  balance: z.number(),
  email: z.string(),
  plan: z.string(),
  bytes: z.number(),
  duration: z.number(),
  note: z.string(),
  actor: z.string(),
});
export const BillingTransactionPageSchema = z.object({
  items: z.array(BillingTransactionSchema),
  total: z.number(),
  page: z.number(),
  pageSize: z.number(),
});
export type BillingTransaction = z.infer<typeof BillingTransactionSchema>;
