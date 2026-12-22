import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Space, Tag } from 'antd';
import type { TableColumnsType } from 'antd';

import { useShopChange, useShopPage } from '@/api/queries/useShop';
import { useDatepicker } from '@/hooks/useDatepicker';
import Money from '@/pages/billing/Money';
import type { ShopBot, ShopCustomer } from '@/schemas/shop';
import { IntlUtil } from '@/utils';
import PagedTable, { useShopFilter } from './PagedTable';
import WalletModal from './WalletModal';

export default function CustomersTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const { datepicker } = useDatepicker();
  const { filter, patch } = useShopFilter();
  const customers = useShopPage(bot.id, 'customers', filter);
  const change = useShopChange();
  const [wallet, setWallet] = useState<ShopCustomer | null>(null);

  const columns: TableColumnsType<ShopCustomer> = [
    {
      title: t('pages.shop.customer'),
      key: 'customer',
      render: (_v, c) => (
        <Space>
          {c.name}
          {c.username && `@${c.username}`}
          {c.blocked && <Tag color="red">{t('pages.shop.blocked')}</Tag>}
        </Space>
      ),
    },
    { title: 'Telegram ID', dataIndex: 'chatId' },
    {
      title: t('pages.audit.time'),
      dataIndex: 'createdAt',
      render: (at: number) => IntlUtil.formatDate(at, datepicker),
    },
    {
      title: t('pages.billing.balance'),
      dataIndex: 'balance',
      render: (balance: number) => <Money amount={balance} />,
    },
    {
      title: t('pages.clients.actions'),
      key: 'actions',
      render: (_v, c) => (
        <Space>
          <Button size="small" onClick={() => setWallet(c)}>
            {t('pages.shop.wallet')}
          </Button>
          <Button
            size="small"
            danger={!c.blocked}
            onClick={() =>
              change.mutate({
                path: `/${bot.id}/customers/block/${c.id}`,
                body: { blocked: !c.blocked },
              })
            }
          >
            {t(c.blocked ? 'pages.shop.unblock' : 'pages.shop.block')}
          </Button>
        </Space>
      ),
    },
  ];
  return (
    <>
      <PagedTable query={customers} filter={filter} patch={patch} columns={columns} />
      {wallet && (
        <WalletModal
          key={wallet.id}
          bot={bot}
          customer={customers.data?.items.find((c) => c.id === wallet.id) ?? wallet}
          onClose={() => setWallet(null)}
        />
      )}
    </>
  );
}
