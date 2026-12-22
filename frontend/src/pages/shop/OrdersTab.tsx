import { useTranslation } from 'react-i18next';
import { Button, Modal, Space, Tag, Typography } from 'antd';
import type { TableColumnsType } from 'antd';

import { useShopChange, useShopPage } from '@/api/queries/useShop';
import { useDatepicker } from '@/hooks/useDatepicker';
import Money from '@/pages/billing/Money';
import type { ShopBot, ShopOrder } from '@/schemas/shop';
import { IntlUtil } from '@/utils';
import PagedTable, { useShopFilter } from './PagedTable';

const STATUS_COLORS: Record<string, string> = {
  open: 'blue',
  delivering: 'gold',
  done: 'green',
  failed: 'red',
  canceled: 'default',
  unclear: 'orange',
};

export default function OrdersTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const { datepicker } = useDatepicker();
  const [modal, modalContextHolder] = Modal.useModal();
  const { filter, patch } = useShopFilter();
  const orders = useShopPage(bot.id, 'orders', filter);
  const change = useShopChange();

  const resolve = (order: ShopOrder, delivered: boolean) =>
    modal.confirm({
      title: `${t(delivered ? 'pages.shop.delivered' : 'pages.shop.refund')}: ${order.email}`,
      content: t('pages.shop.unclearHint'),
      okText: t('confirm'),
      cancelText: t('cancel'),
      onOk: () =>
        change.mutateAsync({
          path: `/${bot.id}/orders/resolve/${order.id}`,
          body: { delivered },
        }),
    });

  const columns: TableColumnsType<ShopOrder> = [
    { title: '#', dataIndex: 'id' },
    {
      title: t('pages.audit.time'),
      dataIndex: 'createdAt',
      render: (at: number) => IntlUtil.formatDate(at, datepicker),
    },
    { title: t('pages.shop.customer'), dataIndex: 'customer' },
    {
      title: t('pages.billing.kind'),
      dataIndex: 'kind',
      render: (kind: string) => t(`pages.shop.orderKinds.${kind}`),
    },
    { title: t('pages.billing.plan'), dataIndex: 'plan' },
    {
      title: t('pages.billing.price'),
      dataIndex: 'price',
      render: (price: number, order) => (
        <Space size={4}>
          <Money amount={price} />
          {order.discountCode && <Tag>{order.discountCode}</Tag>}
        </Space>
      ),
    },
    { title: t('pages.billing.client'), dataIndex: 'email' },
    {
      title: t('status'),
      dataIndex: 'status',
      render: (status: string, order) => (
        <Space orientation="vertical" size={4}>
          <Tag color={STATUS_COLORS[status]}>{t(`pages.shop.orderStatus.${status}`)}</Tag>
          {order.message && <Typography.Text type="danger">{order.message}</Typography.Text>}
          {status === 'unclear' && (
            <Space>
              <Button size="small" onClick={() => resolve(order, true)}>
                {t('pages.shop.delivered')}
              </Button>
              <Button size="small" danger onClick={() => resolve(order, false)}>
                {t('pages.shop.refund')}
              </Button>
            </Space>
          )}
        </Space>
      ),
    },
  ];
  return (
    <>
      {modalContextHolder}
      <PagedTable
        query={orders}
        filter={filter}
        patch={patch}
        columns={columns}
        statuses={Object.keys(STATUS_COLORS).map((status) => ({
          value: status,
          label: t(`pages.shop.orderStatus.${status}`),
        }))}
      />
    </>
  );
}
