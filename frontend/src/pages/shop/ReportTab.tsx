import { useTranslation } from 'react-i18next';
import { Descriptions, Skeleton } from 'antd';

import { useShopReport } from '@/api/queries/useShop';
import Money from '@/pages/billing/Money';
import type { ShopBot } from '@/schemas/shop';
import LoadError from './LoadError';

export default function ReportTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const report = useShopReport(bot.id);
  if (report.isLoadingError) return <LoadError query={report} />;
  if (!report.data) return <Skeleton active />;
  const r = report.data;
  const money = (key: string, label: string, amount: number) => ({
    key,
    label,
    children: <Money amount={amount} />,
  });
  return (
    <Descriptions
      bordered
      size="small"
      column={{ xs: 1, md: 2, xl: 3 }}
      title={t('pages.billing.currencyNote')}
      items={[
        money('today', t('pages.shop.salesToday'), r.salesToday),
        money('month', t('pages.shop.salesMonth'), r.salesMonth),
        money('sales', t('pages.shop.salesTotal'), r.sales),
        { key: 'orders', label: t('pages.shop.orders'), children: r.orders },
        { key: 'customers', label: t('pages.shop.customers'), children: r.customers },
        { key: 'services', label: t('pages.shop.services'), children: r.services },
        ...Object.entries(r.received).map(([method, amount]) =>
          money(
            method,
            `${t('pages.shop.received')}: ${t(`pages.shop.methods.${method}`)}`,
            amount,
          ),
        ),
        money('wallets', t('pages.shop.walletTotal'), r.walletTotal),
        money('referrals', t('pages.shop.referrals'), r.referrals),
        { key: 'pending', label: t('pages.shop.pendingReviews'), children: r.pendingReviews },
      ]}
    />
  );
}
