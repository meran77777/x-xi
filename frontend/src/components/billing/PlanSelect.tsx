import { useTranslation } from 'react-i18next';
import { Select } from 'antd';

import type { BillingPlan } from '@/schemas/billing';

interface PlanSelectProps {
  id: string;
  plans: BillingPlan[];
  value: number;
  onChange: (planId: number) => void;
}

/** The plans on sale, with 0 for free amounts. */
export default function PlanSelect({ id, plans, value, onChange }: PlanSelectProps) {
  const { t } = useTranslation();
  return (
    <Select
      id={id}
      value={value}
      onChange={onChange}
      options={[
        { value: 0, label: t('pages.billing.custom') },
        ...plans
          .filter((plan) => plan.enabled)
          .map((plan) => ({
            value: plan.id,
            label: `${plan.name} — ${t('pages.billing.toman', { amount: plan.price.toLocaleString() })}`,
          })),
      ]}
    />
  );
}
