import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Result, Space, Table, Tag } from 'antd';
import type { TableColumnsType } from 'antd';

import { useBillingAccounts } from '@/api/queries/useBilling';
import type { BillingAccount } from '@/schemas/billing';
import EntryModal from './EntryModal';
import Money from './Money';
import PricesModal from './PricesModal';

type Dialog = 'prices' | 'entry';

export default function AccountsTab() {
  const { t } = useTranslation();
  const accounts = useBillingAccounts();
  const [dialog, setDialog] = useState<{
    session: number;
    open: Dialog | null;
    account: BillingAccount | null;
  }>({ session: 0, open: null, account: null });
  const show = (open: Dialog, account: BillingAccount) =>
    setDialog((prev) => ({ session: prev.session + 1, open, account }));
  const close = () => setDialog((prev) => ({ ...prev, open: null }));

  const money = (amount: number) => <Money amount={amount} />;
  const columns: TableColumnsType<BillingAccount> = [
    { title: t('pages.audit.admin'), dataIndex: 'username' },
    {
      title: t('pages.billing.balance'),
      dataIndex: 'balance',
      render: (amount: number) => <Money amount={amount} signed />,
    },
    { title: t('pages.billing.debtLimit'), dataIndex: 'debtLimit', render: money },
    { title: t('pages.billing.sales'), dataIndex: 'sales', render: money },
    { title: t('pages.billing.payments'), dataIndex: 'payments', render: money },
    {
      title: t('pages.billing.billed'),
      dataIndex: 'billed',
      render: (billed: boolean) => (
        <Tag color={billed ? 'green' : undefined}>{t(billed ? 'enabled' : 'disabled')}</Tag>
      ),
    },
    {
      title: t('pages.clients.actions'),
      key: 'actions',
      render: (_v, account) => (
        <Space>
          <Button size="small" type="primary" onClick={() => show('entry', account)}>
            {t('pages.billing.addEntry')}
          </Button>
          <Button size="small" onClick={() => show('prices', account)}>
            {t('pages.billing.prices')}
          </Button>
        </Space>
      ),
    },
  ];

  if (accounts.isLoadingError) {
    return (
      <Result
        status="error"
        title={t('somethingWentWrong')}
        subTitle={accounts.error.message}
        extra={<Button onClick={() => accounts.refetch()}>{t('refresh')}</Button>}
      />
    );
  }
  return (
    <>
      <Table
        size="small"
        rowKey="userId"
        loading={accounts.isPending}
        columns={columns}
        dataSource={accounts.data}
        pagination={false}
        scroll={{ x: 'max-content' }}
      />
      {dialog.account && (
        <>
          <PricesModal
            key={`prices-${dialog.session}`}
            open={dialog.open === 'prices'}
            account={dialog.account}
            onClose={close}
          />
          <EntryModal
            key={`entry-${dialog.session}`}
            open={dialog.open === 'entry'}
            account={dialog.account}
            onClose={close}
          />
        </>
      )}
    </>
  );
}
