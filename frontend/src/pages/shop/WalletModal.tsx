import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Form, Modal, Tag } from 'antd';
import type { TableColumnsType } from 'antd';

import { useShopChange, useShopPage } from '@/api/queries/useShop';
import { useDatepicker } from '@/hooks/useDatepicker';
import Money from '@/pages/billing/Money';
import type { ShopBot, ShopCustomer, ShopWalletEntry } from '@/schemas/shop';
import { IntlUtil } from '@/utils';
import PagedTable, { useShopFilter } from './PagedTable';
import { NumberField, TextField } from './fields';

interface WalletModalProps {
  bot: ShopBot;
  customer: ShopCustomer;
  onClose: () => void;
}

export default function WalletModal({ bot, customer, onClose }: WalletModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { datepicker } = useDatepicker();
  const { filter, patch } = useShopFilter({ pageSize: 10, customerId: customer.id });
  const wallet = useShopPage(bot.id, 'wallet', filter);
  const change = useShopChange();
  const [amount, setAmount] = useState(0);
  const [note, setNote] = useState('');

  async function adjust() {
    const msg = await change.mutateAsync({
      path: `/${bot.id}/customers/wallet/${customer.id}`,
      body: { amount, note },
    });
    if (!msg?.success) return;
    setAmount(0);
    setNote('');
  }

  const columns: TableColumnsType<ShopWalletEntry> = [
    {
      title: t('pages.audit.time'),
      dataIndex: 'at',
      render: (at: number) => IntlUtil.formatDate(at, datepicker),
    },
    {
      title: t('pages.billing.kind'),
      dataIndex: 'kind',
      render: (kind: string) => <Tag>{t(`pages.shop.walletKinds.${kind}`)}</Tag>,
    },
    {
      title: t('pages.billing.amount'),
      dataIndex: 'amount',
      render: (value: number) => <Money amount={value} signed />,
    },
    {
      title: t('pages.billing.balance'),
      dataIndex: 'balance',
      render: (value: number) => <Money amount={value} />,
    },
    { title: t('pages.shop.order'), dataIndex: 'orderId', render: (id: number) => id || '' },
    { title: t('pages.billing.note'), dataIndex: 'note' },
    { title: t('pages.audit.admin'), dataIndex: 'actor' },
  ];
  return (
    <Modal
      open
      width={820}
      title={
        <>
          {t('pages.shop.wallet')}: {customer.name || customer.chatId} —{' '}
          <Money amount={customer.balance} />
        </>
      }
      footer={null}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <NumberField
          id={`${uid}-amount`}
          label={`${t('pages.billing.amount')} (${t('pages.billing.currency')})`}
          hint={t('pages.billing.adjustmentHint')}
          min={-customer.balance}
          value={amount}
          onChange={setAmount}
        />
        <TextField
          id={`${uid}-note`}
          label={t('pages.billing.note')}
          value={note}
          onChange={setNote}
        />
        <Button
          type="primary"
          disabled={amount === 0}
          loading={change.isPending}
          onClick={adjust}
          style={{ marginBottom: 16 }}
        >
          {t('pages.shop.adjustWallet')}
        </Button>
      </Form>
      <PagedTable
        query={wallet}
        filter={filter}
        patch={patch}
        columns={columns}
        searchable={false}
      />
    </Modal>
  );
}
