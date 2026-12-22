import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Image, Popconfirm, Space, Tag } from 'antd';
import type { TableColumnsType } from 'antd';

import { shopReceiptUrl, useShopChange, useShopPage } from '@/api/queries/useShop';
import { useDatepicker } from '@/hooks/useDatepicker';
import Money from '@/pages/billing/Money';
import type { ShopBot, ShopPayment } from '@/schemas/shop';
import { IntlUtil } from '@/utils';
import PagedTable, { useShopFilter } from './PagedTable';

const STATUS_COLORS: Record<string, string> = {
  review: 'orange',
  pending: 'blue',
  paid: 'green',
  rejected: 'red',
  expired: 'default',
};

export default function PaymentsTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const { datepicker } = useDatepicker();
  const { filter, patch } = useShopFilter();
  const payments = useShopPage(bot.id, 'payments', filter);
  const change = useShopChange();
  const [receipt, setReceipt] = useState(0);
  const decide = (payment: ShopPayment, decision: 'approve' | 'reject') =>
    change.mutateAsync({ path: `/${bot.id}/payments/${decision}/${payment.id}` });

  const columns: TableColumnsType<ShopPayment> = [
    { title: '#', dataIndex: 'id' },
    {
      title: t('pages.audit.time'),
      dataIndex: 'createdAt',
      render: (at: number) => IntlUtil.formatDate(at, datepicker),
    },
    { title: t('pages.shop.customer'), dataIndex: 'customer' },
    {
      title: t('pages.shop.method'),
      dataIndex: 'method',
      render: (method: string) => t(`pages.shop.methods.${method}`),
    },
    {
      title: t('pages.billing.amount'),
      dataIndex: 'amount',
      render: (amount: number) => <Money amount={amount} />,
    },
    {
      title: t('pages.shop.order'),
      dataIndex: 'orderId',
      render: (id: number) => id || t('pages.shop.walletKinds.topup'),
    },
    {
      title: t('status'),
      dataIndex: 'status',
      render: (status: string) => (
        <Tag color={STATUS_COLORS[status]}>{t(`pages.shop.paymentStatus.${status}`)}</Tag>
      ),
    },
    { title: t('pages.audit.admin'), dataIndex: 'actor' },
    {
      title: t('pages.clients.actions'),
      key: 'actions',
      render: (_v, payment) => (
        <Space>
          {payment.hasReceipt && (
            <Button size="small" onClick={() => setReceipt(payment.id)}>
              {t('pages.shop.receipt')}
            </Button>
          )}
          {payment.status === 'review' && (
            <>
              <Popconfirm
                title={t('pages.shop.approve')}
                description={<Money amount={payment.amount} />}
                okText={t('confirm')}
                cancelText={t('cancel')}
                onConfirm={() => decide(payment, 'approve')}
              >
                <Button size="small" type="primary">
                  {t('pages.shop.approve')}
                </Button>
              </Popconfirm>
              <Popconfirm
                title={t('pages.shop.reject')}
                description={<Money amount={payment.amount} />}
                okText={t('confirm')}
                cancelText={t('cancel')}
                onConfirm={() => decide(payment, 'reject')}
              >
                <Button size="small" danger>
                  {t('pages.shop.reject')}
                </Button>
              </Popconfirm>
            </>
          )}
        </Space>
      ),
    },
  ];
  return (
    <>
      <PagedTable
        query={payments}
        filter={filter}
        patch={patch}
        columns={columns}
        statuses={Object.keys(STATUS_COLORS).map((status) => ({
          value: status,
          label: t(`pages.shop.paymentStatus.${status}`),
        }))}
      />
      {receipt > 0 && (
        <Image
          alt={t('pages.shop.receipt')}
          src={shopReceiptUrl(bot.id, receipt)}
          style={{ display: 'none' }}
          preview={{ open: true, onOpenChange: (open) => !open && setReceipt(0) }}
        />
      )}
    </>
  );
}
