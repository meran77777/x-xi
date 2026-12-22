import { useTranslation } from 'react-i18next';
import { Alert, Col, Row, Statistic } from 'antd';

import { useOwnBillingAccount } from '@/api/queries/useBilling';

/** The signed-in admin's balance and prices. */
export default function OwnAccount() {
  const { t } = useTranslation();
  const { data: account, error } = useOwnBillingAccount();
  if (error) return <Alert type="error" title={error.message} style={{ marginBottom: 16 }} />;
  if (!account) return null;
  const figures = [
    { key: 'balance', value: account.balance },
    { key: 'credit', value: account.balance + account.debtLimit },
    { key: 'sales', value: account.sales },
    { key: 'payments', value: account.payments },
    ...(account.billed && account.customSales
      ? [
          { key: 'pricePerGB', value: account.pricePerGB },
          { key: 'pricePerDay', value: account.pricePerDay },
        ]
      : []),
  ];
  return (
    <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
      {figures.map(({ key, value }) => (
        <Col key={key} xs={12} md={8} xl={4}>
          <Statistic
            title={t(`pages.billing.${key}`)}
            value={value}
            styles={{ content: { direction: 'ltr', unicodeBidi: 'isolate' } }}
          />
        </Col>
      ))}
    </Row>
  );
}
