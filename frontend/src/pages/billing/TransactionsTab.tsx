import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Input, Result, Select, Space, Table, Tag } from 'antd';
import type { TableColumnsType } from 'antd';
import { SearchOutlined } from '@ant-design/icons';

import { useAdminsQuery } from '@/api/queries/useAdmins';
import { useBillingTransactions, type TransactionFilter } from '@/api/queries/useBilling';
import { useDatepicker } from '@/hooks/useDatepicker';
import { isRestrictedAdmin } from '@/lib/admin/access';
import { DAY_MS, UNLIMITED } from '@/lib/billing/sale';
import type { BillingTransaction } from '@/schemas/billing';
import { IntlUtil, SizeFormatter } from '@/utils';
import Money from './Money';

const KIND_COLORS: Record<string, string> = {
  create: 'blue',
  renew: 'purple',
  payment: 'green',
  adjustment: 'orange',
};

export default function TransactionsTab() {
  const { t } = useTranslation();
  const { datepicker } = useDatepicker();
  const restricted = isRestrictedAdmin();
  const admins = useAdminsQuery(!restricted);
  const [filter, setFilter] = useState<TransactionFilter>({
    page: 1,
    pageSize: 25,
    userId: 0,
    kind: '',
    search: '',
  });
  const patch = (change: Partial<TransactionFilter>) =>
    setFilter((prev) => ({ ...prev, page: 1, ...change }));
  const log = useBillingTransactions(filter);

  function sold(row: BillingTransaction): string {
    const parts: string[] = [];
    if (row.bytes !== 0) {
      parts.push(row.bytes === UNLIMITED ? '∞ GB' : SizeFormatter.sizeFormat(row.bytes));
    }
    if (row.duration !== 0) {
      const days =
        row.duration === UNLIMITED ? '∞' : String(Math.round((row.duration / DAY_MS) * 10) / 10);
      parts.push(t('pages.billing.days', { count: days }));
    }
    return parts.join(' · ');
  }

  const columns: TableColumnsType<BillingTransaction> = [
    {
      title: t('pages.audit.time'),
      dataIndex: 'at',
      render: (at: number) => IntlUtil.formatDate(at, datepicker),
    },
    ...(restricted ? [] : [{ title: t('pages.audit.admin'), dataIndex: 'username' }]),
    {
      title: t('pages.billing.kind'),
      dataIndex: 'kind',
      render: (kind: string) => (
        <Tag color={KIND_COLORS[kind]}>{t(`pages.billing.kinds.${kind}`)}</Tag>
      ),
    },
    { title: t('pages.billing.client'), dataIndex: 'email' },
    {
      title: t('pages.billing.sold'),
      key: 'sold',
      render: (_v, row) => (
        <>
          {row.plan && <Tag style={{ marginInlineEnd: 8 }}>{row.plan}</Tag>}
          {sold(row)}
        </>
      ),
    },
    {
      title: t('pages.billing.amount'),
      dataIndex: 'amount',
      render: (amount: number) => <Money amount={amount} signed />,
    },
    {
      title: t('pages.billing.balance'),
      dataIndex: 'balance',
      render: (balance: number) => <Money amount={balance} />,
    },
    { title: t('pages.billing.note'), dataIndex: 'note' },
  ];

  return (
    <>
      <Space wrap style={{ marginBottom: 12 }}>
        <Input
          allowClear
          prefix={<SearchOutlined aria-hidden />}
          placeholder={t('search')}
          aria-label={t('search')}
          value={filter.search}
          onChange={(e) => patch({ search: e.target.value })}
          style={{ width: 240 }}
        />
        {!restricted && (
          <Select
            aria-label={t('pages.audit.admin')}
            value={filter.userId}
            onChange={(userId) => patch({ userId })}
            style={{ minWidth: 160 }}
            options={[
              { value: 0, label: t('all') },
              ...(admins.data ?? []).map((a) => ({ value: a.id, label: a.username })),
            ]}
          />
        )}
        <Select
          aria-label={t('pages.billing.kind')}
          value={filter.kind}
          onChange={(kind) => patch({ kind })}
          style={{ minWidth: 160 }}
          options={[
            { value: '', label: t('all') },
            ...Object.keys(KIND_COLORS).map((kind) => ({
              value: kind,
              label: t(`pages.billing.kinds.${kind}`),
            })),
          ]}
        />
      </Space>
      {log.isLoadingError ? (
        <Result
          status="error"
          title={t('somethingWentWrong')}
          subTitle={log.error.message}
          extra={<Button onClick={() => log.refetch()}>{t('refresh')}</Button>}
        />
      ) : (
        <Table
          size="small"
          rowKey="id"
          loading={log.isPending}
          columns={columns}
          dataSource={log.data?.items}
          scroll={{ x: 'max-content' }}
          pagination={{
            current: filter.page,
            pageSize: filter.pageSize,
            total: log.data?.total,
            onChange: (page, pageSize) =>
              patch({ page: pageSize === filter.pageSize ? page : 1, pageSize }),
          }}
        />
      )}
    </>
  );
}
