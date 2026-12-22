import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Input, InputNumber, Modal, Radio } from 'antd';

import { useBillingMutations, type BillingEntry } from '@/api/queries/useBilling';
import type { BillingAccount } from '@/schemas/billing';

interface EntryModalProps {
  open: boolean;
  account: BillingAccount;
  onClose: () => void;
}

export default function EntryModal({ open, account, onClose }: EntryModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { addEntry } = useBillingMutations();
  const [kind, setKind] = useState<BillingEntry['kind']>('payment');
  const [amount, setAmount] = useState<number | null>(null);
  const [note, setNote] = useState('');
  const valid = !!amount && (kind === 'adjustment' || amount > 0);

  async function submit() {
    const msg = await addEntry.mutateAsync({
      userId: account.userId,
      entry: { kind, amount: amount ?? 0, note },
    });
    if (msg?.success) onClose();
  }

  return (
    <Modal
      open={open}
      title={`${t('pages.billing.addEntry')} — ${account.username}`}
      okText={t('save')}
      cancelText={t('cancel')}
      okButtonProps={{ disabled: !valid }}
      confirmLoading={addEntry.isPending}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Form.Item>
          <Radio.Group
            aria-label={t('pages.billing.kind')}
            value={kind}
            onChange={(e) => setKind(e.target.value)}
            options={[
              { value: 'payment', label: t('pages.billing.kinds.payment') },
              { value: 'adjustment', label: t('pages.billing.kinds.adjustment') },
            ]}
          />
        </Form.Item>
        <Form.Item
          label={t('pages.billing.amount')}
          htmlFor={`${uid}-amount`}
          extra={kind === 'adjustment' && t('pages.billing.adjustmentHint')}
        >
          <InputNumber<number>
            id={`${uid}-amount`}
            precision={0}
            value={amount}
            formatter={(v) =>
              v === undefined || Number.isNaN(Number(v)) ? '' : Number(v).toLocaleString('en-US')
            }
            parser={(v) => Number((v ?? '').replace(/,/g, ''))}
            onChange={setAmount}
            style={{ width: '100%' }}
          />
        </Form.Item>
        <Form.Item label={t('pages.billing.note')} htmlFor={`${uid}-note`}>
          <Input
            id={`${uid}-note`}
            maxLength={500}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}
