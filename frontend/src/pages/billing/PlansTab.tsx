import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Modal, Result, Space, Table, Tag } from 'antd';
import type { TableColumnsType } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';

import { useBillingMutations, useBillingPlans } from '@/api/queries/useBilling';
import { isRestrictedAdmin } from '@/lib/admin/access';
import type { BillingPlan } from '@/schemas/billing';
import Money from './Money';
import PlanModal from './PlanModal';

export default function PlansTab() {
  const { t } = useTranslation();
  const [modal, modalContextHolder] = Modal.useModal();
  const plans = useBillingPlans();
  const { removePlan } = useBillingMutations();
  const readOnly = isRestrictedAdmin();
  const [form, setForm] = useState<{
    session: number;
    open: boolean;
    plan: BillingPlan | null;
  }>({ session: 0, open: false, plan: null });
  const openForm = (plan: BillingPlan | null) =>
    setForm((prev) => ({ session: prev.session + 1, open: true, plan }));

  const confirmDelete = (plan: BillingPlan) =>
    modal.confirm({
      title: t('pages.billing.deletePlan', { name: plan.name }),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: () => removePlan.mutateAsync(plan.id),
    });

  const limit = (value: number) => (value === 0 ? t('unlimited') : value);
  const columns: TableColumnsType<BillingPlan> = [
    { title: t('pages.billing.planName'), dataIndex: 'name' },
    { title: t('pages.clients.expireDays'), dataIndex: 'days', render: limit },
    { title: 'GB', dataIndex: 'totalGB', render: limit },
    {
      title: `${t('pages.billing.price')} (${t('pages.billing.currency')})`,
      dataIndex: 'price',
      render: (price: number) => <Money amount={price} />,
    },
  ];
  if (!readOnly) {
    columns.push(
      {
        title: t('status'),
        dataIndex: 'enabled',
        render: (enabled: boolean) => (
          <Tag color={enabled ? 'green' : 'red'}>{t(enabled ? 'enabled' : 'disabled')}</Tag>
        ),
      },
      {
        title: t('pages.clients.actions'),
        key: 'actions',
        render: (_v, plan) => (
          <Space size={0}>
            <Button
              type="text"
              icon={<EditOutlined aria-hidden />}
              aria-label={`${t('edit')}: ${plan.name}`}
              onClick={() => openForm(plan)}
            />
            <Button
              type="text"
              danger
              icon={<DeleteOutlined aria-hidden />}
              aria-label={`${t('delete')}: ${plan.name}`}
              onClick={() => confirmDelete(plan)}
            />
          </Space>
        ),
      },
    );
  }

  if (plans.isLoadingError) {
    return (
      <Result
        status="error"
        title={t('somethingWentWrong')}
        subTitle={plans.error.message}
        extra={<Button onClick={() => plans.refetch()}>{t('refresh')}</Button>}
      />
    );
  }
  return (
    <>
      {modalContextHolder}
      {!readOnly && (
        <Button
          type="primary"
          icon={<PlusOutlined aria-hidden />}
          onClick={() => openForm(null)}
          style={{ marginBottom: 12 }}
        >
          {t('pages.billing.addPlan')}
        </Button>
      )}
      <Table
        size="small"
        rowKey="id"
        loading={plans.isPending}
        columns={columns}
        dataSource={plans.data}
        pagination={false}
        scroll={{ x: 'max-content' }}
      />
      <PlanModal
        key={form.session}
        open={form.open}
        plan={form.plan}
        onClose={() => setForm((prev) => ({ ...prev, open: false }))}
      />
    </>
  );
}
