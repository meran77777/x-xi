import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Form, InputNumber, Modal, message } from 'antd';

import { useBillingMutations, useBillingPlans } from '@/api/queries/useBilling';
import { PlanSelect, SaleQuote } from '@/components/billing';
import { DAY_MS } from '@/lib/billing/sale';
import { SizeFormatter } from '@/utils';

interface RenewModalProps {
  open: boolean;
  emails: string[];
  onClose: () => void;
  onRenewed: () => void;
}

export default function RenewModal({ open, emails, onClose, onRenewed }: RenewModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const [messageApi, messageContextHolder] = message.useMessage();
  const { data: plans = [] } = useBillingPlans();
  const { renew } = useBillingMutations();
  const [planId, setPlanId] = useState(0);
  const [addDays, setAddDays] = useState(30);
  const [addGB, setAddGB] = useState(0);
  const plan = plans.find((p) => p.id === planId);

  async function submit() {
    const msg = await renew.mutateAsync({ emails, planId, addDays, addGB });
    if (!msg?.success) return;
    const ok = msg.obj?.adjusted ?? 0;
    const skipped = msg.obj?.skipped ?? [];
    if (skipped.length === 0) {
      messageApi.success(t('pages.clients.toasts.bulkAdjusted', { count: ok }));
    } else {
      messageApi.warning(
        `${t('pages.clients.toasts.bulkAdjustedMixed', { ok, skipped: skipped.length })} — ${skipped[0].reason}`,
      );
    }
    onRenewed();
    onClose();
  }

  return (
    <>
      {messageContextHolder}
      <Modal
        open={open}
        title={`${t('pages.billing.renew')} — ${emails.length === 1 ? emails[0] : emails.length}`}
        okText={t('pages.billing.renew')}
        cancelText={t('cancel')}
        okButtonProps={{ disabled: !planId && !addDays && !addGB }}
        confirmLoading={renew.isPending}
        onOk={submit}
        onCancel={onClose}
      >
        <Alert type="info" title={t('pages.billing.renewHint')} style={{ marginBottom: 16 }} />
        <Form layout="vertical">
          {plans.length > 0 && (
            <Form.Item label={t('pages.billing.plan')} htmlFor={`${uid}-plan`}>
              <PlanSelect id={`${uid}-plan`} plans={plans} value={planId} onChange={setPlanId} />
            </Form.Item>
          )}
          {!planId && (
            <>
              <Form.Item label={t('pages.clients.addDays')} htmlFor={`${uid}-days`}>
                <InputNumber
                  id={`${uid}-days`}
                  min={0}
                  precision={0}
                  value={addDays}
                  onChange={(v) => setAddDays(v ?? 0)}
                  style={{ width: '100%' }}
                />
              </Form.Item>
              <Form.Item label={t('pages.clients.addTrafficGB')} htmlFor={`${uid}-gb`}>
                <InputNumber
                  id={`${uid}-gb`}
                  min={0}
                  precision={0}
                  value={addGB}
                  onChange={(v) => setAddGB(v ?? 0)}
                  style={{ width: '100%' }}
                />
              </Form.Item>
            </>
          )}
          <SaleQuote
            plan={plan}
            count={emails.length}
            saleAt={() =>
              plan
                ? { bytes: 1, duration: 1 }
                : { bytes: addGB * SizeFormatter.ONE_GB, duration: addDays * DAY_MS }
            }
          />
        </Form>
      </Modal>
    </>
  );
}
