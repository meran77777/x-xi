import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Empty,
  Layout,
  Modal,
  Select,
  Space,
  Tabs,
  Tag,
  message,
} from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';

import { useShopBots, useShopChange } from '@/api/queries/useShop';
import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import { isRestrictedAdmin } from '@/lib/admin/access';
import type { ShopBot } from '@/schemas/shop';
import { setMessageInstance } from '@/utils/messageBus';
import BotModal from './BotModal';
import BroadcastTab from './BroadcastTab';
import CustomersTab from './CustomersTab';
import DiscountsTab from './DiscountsTab';
import LoadError from './LoadError';
import OrdersTab from './OrdersTab';
import PaymentsTab from './PaymentsTab';
import ReportTab from './ReportTab';
import ShopPlansTab from './ShopPlansTab';

export default function ShopPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [messageApi, messageContextHolder] = message.useMessage();
  const [modal, modalContextHolder] = Modal.useModal();
  useEffect(() => setMessageInstance(messageApi), [messageApi]);
  const bots = useShopBots();
  const change = useShopChange();
  const [selected, setSelected] = useState(0);
  const [form, setForm] = useState<{ session: number; open: boolean; bot: ShopBot | null }>({
    session: 0,
    open: false,
    bot: null,
  });
  const openForm = (bot: ShopBot | null) =>
    setForm((prev) => ({ session: prev.session + 1, open: true, bot }));
  const bot = bots.data?.find((b) => b.id === selected) ?? bots.data?.[0];

  const confirmDelete = (target: ShopBot) =>
    modal.confirm({
      title: t('pages.shop.deleteBot', { name: target.name }),
      content: t('pages.shop.deleteBotHint'),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: () => change.mutateAsync({ path: `/del/${target.id}` }),
    });

  const label = (b: ShopBot) => (isRestrictedAdmin() ? b.name : `${b.name} (${owner(b)})`);
  const owner = (b: ShopBot) => b.ownerName || t('pages.admins.mainAdmin');

  function body() {
    if (bots.isLoadingError) {
      return <LoadError query={bots} />;
    }
    if (!bot) return bots.data && <Empty description={t('pages.shop.noBots')} />;
    const problem = bot.enabled ? bot.status.problem : '';
    const tab = (key: string, labelKey: string, Tab: typeof ReportTab) => ({
      key,
      label: t(labelKey),
      children: <Tab bot={bot} />,
    });
    return (
      <>
        <Space wrap style={{ marginBottom: 12 }}>
          <Select
            aria-label={t('menu.shop')}
            value={bot.id}
            onChange={setSelected}
            style={{ minWidth: 220 }}
            options={bots.data?.map((b) => ({ value: b.id, label: label(b) }))}
          />
          <Tag color={bot.status.running ? 'green' : bot.enabled ? 'orange' : 'default'}>
            {bot.enabled
              ? t(bot.status.running ? 'pages.shop.running' : 'pages.shop.notRunning')
              : t('disabled')}
          </Tag>
          {bot.status.username && (
            <a href={`https://t.me/${bot.status.username}`} target="_blank" rel="noreferrer">
              @{bot.status.username}
            </a>
          )}
          <Button
            icon={<EditOutlined aria-hidden />}
            aria-label={`${t('edit')}: ${bot.name}`}
            onClick={() => openForm(bot)}
          />
          <Button
            danger
            icon={<DeleteOutlined aria-hidden />}
            aria-label={`${t('delete')}: ${bot.name}`}
            onClick={() => confirmDelete(bot)}
          />
        </Space>
        {problem && <Alert type="warning" showIcon title={problem} style={{ marginBottom: 12 }} />}
        <Tabs
          key={bot.id}
          destroyOnHidden
          items={[
            tab('report', 'pages.shop.report', ReportTab),
            tab('payments', 'pages.billing.payments', PaymentsTab),
            tab('orders', 'pages.shop.orders', OrdersTab),
            tab('customers', 'pages.shop.customers', CustomersTab),
            tab('plans', 'pages.billing.plans', ShopPlansTab),
            tab('discounts', 'pages.shop.discounts', DiscountsTab),
            tab('broadcast', 'pages.shop.broadcast', BroadcastTab),
          ]}
        />
      </>
    );
  }

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      {modalContextHolder}
      <Layout className={`shop-page${isDark ? ' is-dark' : ''}${isUltra ? ' is-ultra' : ''}`}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Card
              size="small"
              title={t('menu.shop')}
              loading={bots.isPending}
              extra={
                <Button
                  type="primary"
                  icon={<PlusOutlined aria-hidden />}
                  onClick={() => openForm(null)}
                >
                  {t('pages.shop.addBot')}
                </Button>
              }
            >
              {body()}
            </Card>
          </Layout.Content>
        </Layout>
      </Layout>
      <BotModal
        key={form.session}
        open={form.open}
        bot={form.bot}
        onSaved={(id) => id && setSelected(id)}
        onClose={() => setForm((prev) => ({ ...prev, open: false }))}
      />
    </ConfigProvider>
  );
}
