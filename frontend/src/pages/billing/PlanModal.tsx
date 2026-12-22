import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Input, InputNumber, Modal, Switch } from 'antd';

import { useBillingMutations } from '@/api/queries/useBilling';
import type { BillingPlan } from '@/schemas/billing';

interface PlanModalProps {
  open: boolean;
  plan: BillingPlan | null;
  onClose: () => void;
}

const NEW_PLAN: BillingPlan = { id: 0, name: '', days: 30, totalGB: 50, price: 0, enabled: true };

export default function PlanModal({ open, plan, onClose }: PlanModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { savePlan } = useBillingMutations();
  const [draft, setDraft] = useState(plan ?? NEW_PLAN);
  const patch = (change: Partial<BillingPlan>) => setDraft((prev) => ({ ...prev, ...change }));

  async function submit() {
    const msg = await savePlan.mutateAsync(draft);
    if (msg?.success) onClose();
  }

  const numberField = (key: 'days' | 'totalGB' | 'price', label: string) => (
    <Form.Item label={label} htmlFor={`${uid}-${key}`}>
      <InputNumber<number>
        id={`${uid}-${key}`}
        min={0}
        precision={0}
        value={draft[key]}
        formatter={(v) => (v === undefined ? '' : Number(v).toLocaleString('en-US'))}
        parser={(v) => Number((v ?? '').replace(/,/g, '')) || 0}
        onChange={(v) => patch({ [key]: v ?? 0 })}
        style={{ width: '100%' }}
      />
    </Form.Item>
  );

  return (
    <Modal
      open={open}
      title={t(plan ? 'pages.billing.editPlan' : 'pages.billing.addPlan')}
      okText={t('save')}
      cancelText={t('cancel')}
      okButtonProps={{ disabled: !draft.name.trim() }}
      confirmLoading={savePlan.isPending}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Form.Item label={t('pages.billing.planName')} htmlFor={`${uid}-name`} required>
          <Input
            id={`${uid}-name`}
            maxLength={100}
            value={draft.name}
            onChange={(e) => patch({ name: e.target.value })}
          />
        </Form.Item>
        {numberField('days', t('pages.billing.planDays'))}
        {numberField('totalGB', t('pages.billing.planGB'))}
        {numberField('price', `${t('pages.billing.price')} (${t('pages.billing.currency')})`)}
        <Form.Item label={t('enable')} htmlFor={`${uid}-enabled`} style={{ marginBottom: 0 }}>
          <Switch
            id={`${uid}-enabled`}
            checked={draft.enabled}
            onChange={(enabled) => patch({ enabled })}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}
