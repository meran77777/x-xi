import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Select } from 'antd';

import { useBillingPlans } from '@/api/queries/useBilling';
import { useShopPlans } from '@/api/queries/useShop';
import Money from '@/pages/billing/Money';
import type { ShopBot, ShopPlan } from '@/schemas/shop';
import ItemsTable from './ItemsTable';
import { NumberField, SwitchField, TextField } from './fields';

const NEW_PLAN: ShopPlan = {
  id: 0,
  name: '',
  days: 30,
  totalGB: 50,
  price: 0,
  enabled: true,
  sort: 0,
  billingPlanId: 0,
};

export default function ShopPlansTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const uid = useId();
  const plans = useShopPlans(bot.id);
  const billing = useBillingPlans();
  const limit = (value: number) => (value === 0 ? t('unlimited') : value);

  return (
    <ItemsTable<ShopPlan>
      path={`/${bot.id}/plans`}
      query={plans}
      blank={NEW_PLAN}
      nameOf={(plan) => plan.name}
      titles={{
        add: 'pages.billing.addPlan',
        edit: 'pages.billing.editPlan',
        remove: 'pages.billing.deletePlan',
      }}
      columns={[
        { title: t('pages.billing.planName'), dataIndex: 'name' },
        { title: t('pages.clients.expireDays'), dataIndex: 'days', render: limit },
        { title: 'GB', dataIndex: 'totalGB', render: limit },
        {
          title: `${t('pages.billing.price')} (${t('pages.billing.currency')})`,
          dataIndex: 'price',
          render: (price: number) => <Money amount={price} />,
        },
      ]}
      fields={(draft, patch) => (
        <Form layout="vertical">
          <TextField
            id={`${uid}-name`}
            label={t('pages.billing.planName')}
            required
            value={draft.name}
            onChange={(name) => patch({ name })}
          />
          <Form.Item
            label={t('pages.shop.billingPlan')}
            htmlFor={`${uid}-billing`}
            extra={t('pages.shop.billingPlanHint')}
          >
            <Select
              id={`${uid}-billing`}
              value={draft.billingPlanId}
              onChange={(billingPlanId) => patch({ billingPlanId })}
              options={[
                { value: 0, label: t('none') },
                ...(billing.data ?? []).map((plan) => ({ value: plan.id, label: plan.name })),
              ]}
            />
          </Form.Item>
          {draft.billingPlanId === 0 && (
            <>
              <NumberField
                id={`${uid}-days`}
                label={t('pages.billing.planDays')}
                value={draft.days}
                onChange={(days) => patch({ days })}
              />
              <NumberField
                id={`${uid}-gb`}
                label={t('pages.billing.planGB')}
                value={draft.totalGB}
                onChange={(totalGB) => patch({ totalGB })}
              />
            </>
          )}
          <NumberField
            id={`${uid}-price`}
            label={`${t('pages.billing.price')} (${t('pages.billing.currency')})`}
            value={draft.price}
            onChange={(price) => patch({ price })}
          />
          <NumberField
            id={`${uid}-sort`}
            label={t('pages.shop.sort')}
            value={draft.sort}
            onChange={(sort) => patch({ sort })}
          />
          <SwitchField
            id={`${uid}-enabled`}
            label={t('enable')}
            value={draft.enabled}
            onChange={(enabled) => patch({ enabled })}
          />
        </Form>
      )}
    />
  );
}
