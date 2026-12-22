import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert } from 'antd';

import { useOwnBillingAccount } from '@/api/queries/useBilling';
import { quoteSale, type Sale } from '@/lib/billing/sale';
import type { BillingPlan } from '@/schemas/billing';

interface SaleQuoteProps {
  saleAt: (now: number) => Sale;
  plan?: BillingPlan;
  count?: number;
}

/** What this write will cost the signed-in admin; nothing when the admin is not charged. */
export default function SaleQuote({ saleAt, plan, count = 1 }: SaleQuoteProps) {
  const { t } = useTranslation();
  // The dialogs unmount their content, so this is the time the dialog was opened.
  const [now] = useState(() => Date.now());
  const { data: account } = useOwnBillingAccount();
  if (!account?.billed) return null;
  const { price, problem } = quoteSale(account, saleAt(now), plan, count);
  const toman = (amount: number) => t('pages.billing.toman', { amount: amount.toLocaleString() });
  const cost = `${t('pages.billing.price')}: ${toman(price)}`;
  return (
    <Alert
      showIcon
      type={problem ? 'warning' : 'info'}
      title={
        problem && problem !== 'insufficient'
          ? t(`pages.billing.${problem}`)
          : `${cost}${problem ? ` — ${t('pages.billing.insufficient')}` : ''}`
      }
      description={`${t('pages.billing.credit')}: ${toman(account.balance + account.debtLimit)}`}
      style={{ marginBottom: 16 }}
    />
  );
}
