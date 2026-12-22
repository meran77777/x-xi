import { z } from 'zod';

export const ShopBotSchema = z.object({
  id: z.number(),
  ownerId: z.number(),
  ownerName: z.string(),
  name: z.string(),
  token: z.string(),
  enabled: z.boolean(),
  language: z.string(),
  operatorChats: z.string(),
  inboundIds: z
    .array(z.number())
    .nullable()
    .transform((ids) => ids ?? []),
  clientPrefix: z.string(),
  limitIp: z.number(),
  welcome: z.string(),
  help: z.string(),
  support: z.string(),
  channel: z.string(),
  cardNumber: z.string(),
  cardHolder: z.string(),
  zarinpalKey: z.string(),
  zarinpalCallback: z.string(),
  nowpaymentsKey: z.string(),
  cryptoCurrency: z.string(),
  usdRate: z.number(),
  testMB: z.number(),
  testHours: z.number(),
  referralPercent: z.number(),
  status: z.object({
    running: z.boolean(),
    username: z.string(),
    problem: z.string(),
    broadcast: z.object({ total: z.number(), sent: z.number(), failed: z.number() }).nullish(),
  }),
});
export const ShopBotListSchema = z.array(ShopBotSchema);
export type ShopBot = z.infer<typeof ShopBotSchema>;
export type ShopBotSettings = Omit<ShopBot, 'ownerId' | 'ownerName' | 'status'>;

export const ShopPlanSchema = z.object({
  id: z.number(),
  name: z.string(),
  days: z.number(),
  totalGB: z.number(),
  price: z.number(),
  enabled: z.boolean(),
  sort: z.number(),
  billingPlanId: z.number(),
});
export const ShopPlanListSchema = z.array(ShopPlanSchema);
export type ShopPlan = z.infer<typeof ShopPlanSchema>;

export const ShopDiscountSchema = z.object({
  id: z.number(),
  code: z.string(),
  percent: z.number(),
  maxUses: z.number(),
  used: z.number(),
  expiresAt: z.number(),
  enabled: z.boolean(),
});
export const ShopDiscountListSchema = z.array(ShopDiscountSchema);
export type ShopDiscount = z.infer<typeof ShopDiscountSchema>;

const page = <T extends z.ZodType>(item: T) =>
  z.object({ items: z.array(item), total: z.number() });

export const ShopOrderSchema = z.object({
  id: z.number(),
  customer: z.string(),
  kind: z.string(),
  status: z.string(),
  plan: z.string(),
  price: z.number(),
  discountCode: z.string(),
  email: z.string(),
  message: z.string(),
  createdAt: z.number(),
});
export const ShopOrderPageSchema = page(ShopOrderSchema);
export type ShopOrder = z.infer<typeof ShopOrderSchema>;

export const ShopPaymentSchema = z.object({
  id: z.number(),
  customer: z.string(),
  orderId: z.number(),
  method: z.string(),
  amount: z.number(),
  status: z.string(),
  hasReceipt: z.boolean(),
  actor: z.string(),
  createdAt: z.number(),
});
export const ShopPaymentPageSchema = page(ShopPaymentSchema);
export type ShopPayment = z.infer<typeof ShopPaymentSchema>;

export const ShopCustomerSchema = z.object({
  id: z.number(),
  chatId: z.number(),
  username: z.string(),
  name: z.string(),
  balance: z.number(),
  blocked: z.boolean(),
  createdAt: z.number(),
});
export const ShopCustomerPageSchema = page(ShopCustomerSchema);
export type ShopCustomer = z.infer<typeof ShopCustomerSchema>;

export const ShopWalletEntrySchema = z.object({
  id: z.number(),
  at: z.number(),
  kind: z.string(),
  amount: z.number(),
  balance: z.number(),
  orderId: z.number(),
  note: z.string(),
  actor: z.string(),
});
export const ShopWalletPageSchema = page(ShopWalletEntrySchema);
export type ShopWalletEntry = z.infer<typeof ShopWalletEntrySchema>;

export const ShopReportSchema = z.object({
  customers: z.number(),
  services: z.number(),
  orders: z.number(),
  salesToday: z.number(),
  salesMonth: z.number(),
  sales: z.number(),
  received: z.record(z.string(), z.number()),
  walletTotal: z.number(),
  referrals: z.number(),
  pendingReviews: z.number(),
});
