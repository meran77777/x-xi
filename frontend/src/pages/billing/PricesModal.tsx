import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, InputNumber, Modal, Switch } from 'antd';

import { useBillingMutations } from '@/api/queries/useBilling';
import type { BillingAccount } from '@/schemas/billing';

interface PricesModalProps {
  open: boolean;
  account: BillingAccount;
  onClose: () => void;
}

export default function PricesModal({ open, account, onClose }: PricesModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { savePrices } = useBillingMutations();
  const [billed, setBilled] = useState(account.billed);
  // An account that was never set up starts with free amounts allowed.
  const [customSales, setCustomSales] = useState(account.customSales || !account.billed);
  const [amounts, setAmounts] = useState({
    pricePerGB: account.pricePerGB,
    pricePerDay: account.pricePerDay,
    debtLimit: account.debtLimit,
  });

  async function submit() {
    const msg = await savePrices.mutateAsync({
      userId: account.userId,
      prices: { billed, customSales, ...amounts },
    });
    if (msg?.success) onClose();
  }

  const amountField = (key: keyof typeof amounts, label: string, extra?: string) => (
    <Form.Item label={label} htmlFor={`${uid}-${key}`} extra={extra}>
      <InputNumber<number>
        id={`${uid}-${key}`}
        min={0}
        precision={0}
        value={amounts[key]}
        formatter={(v) => (v === undefined ? '' : Number(v).toLocaleString('en-US'))}
        parser={(v) => Number((v ?? '').replace(/,/g, '')) || 0}
        onChange={(v) => setAmounts((prev) => ({ ...prev, [key]: v ?? 0 }))}
        style={{ width: '100%' }}
      />
    </Form.Item>
  );

  return (
    <Modal
      open={open}
      title={`${t('pages.billing.prices')} — ${account.username}`}
      okText={t('save')}
      cancelText={t('cancel')}
      confirmLoading={savePrices.isPending}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Form.Item
          label={t('pages.billing.billed')}
          htmlFor={`${uid}-billed`}
          extra={t('pages.billing.billedHint')}
        >
          <Switch id={`${uid}-billed`} checked={billed} onChange={setBilled} />
        </Form.Item>
        {billed && (
          <>
            <Form.Item
              label={t('pages.billing.customSales')}
              htmlFor={`${uid}-custom`}
              extra={t('pages.billing.customSalesHint')}
            >
              <Switch id={`${uid}-custom`} checked={customSales} onChange={setCustomSales} />
            </Form.Item>
            {customSales && (
              <>
                {amountField('pricePerGB', t('pages.billing.pricePerGB'))}
                {amountField('pricePerDay', t('pages.billing.pricePerDay'))}
              </>
            )}
            {amountField(
              'debtLimit',
              t('pages.billing.debtLimit'),
              t('pages.billing.debtLimitHint'),
            )}
          </>
        )}
      </Form>
    </Modal>
  );
}
