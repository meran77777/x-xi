import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Card, ConfigProvider, Layout, Tabs, Typography, message } from 'antd';

import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import { isRestrictedAdmin } from '@/lib/admin/access';
import { setMessageInstance } from '@/utils/messageBus';
import AccountsTab from './AccountsTab';
import OwnAccount from './OwnAccount';
import PlansTab from './PlansTab';
import TransactionsTab from './TransactionsTab';

export default function BillingPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => setMessageInstance(messageApi), [messageApi]);
  const restricted = isRestrictedAdmin();
  const transactions = {
    key: 'transactions',
    label: t('pages.billing.transactions'),
    children: <TransactionsTab />,
  };
  const plans = { key: 'plans', label: t('pages.billing.plans'), children: <PlansTab /> };
  const accounts = {
    key: 'accounts',
    label: t('pages.billing.accounts'),
    children: <AccountsTab />,
  };

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <Layout className={`billing-page${isDark ? ' is-dark' : ''}${isUltra ? ' is-ultra' : ''}`}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Card
              size="small"
              title={t('menu.billing')}
              extra={
                <Typography.Text type="secondary">
                  {t('pages.billing.currencyNote')}
                </Typography.Text>
              }
            >
              {restricted && <OwnAccount />}
              <Tabs
                destroyOnHidden
                items={restricted ? [transactions, plans] : [accounts, plans, transactions]}
              />
            </Card>
          </Layout.Content>
        </Layout>
      </Layout>
    </ConfigProvider>
  );
}
