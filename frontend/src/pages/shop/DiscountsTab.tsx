import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Form } from 'antd';
import dayjs from 'dayjs';

import { useShopDiscounts } from '@/api/queries/useShop';
import DateTimePicker from '@/components/form/DateTimePicker';
import { useDatepicker } from '@/hooks/useDatepicker';
import type { ShopBot, ShopDiscount } from '@/schemas/shop';
import { IntlUtil } from '@/utils';
import ItemsTable from './ItemsTable';
import { NumberField, SwitchField, TextField } from './fields';

const NEW_DISCOUNT: ShopDiscount = {
  id: 0,
  code: '',
  percent: 10,
  maxUses: 0,
  used: 0,
  expiresAt: 0,
  enabled: true,
};

export default function DiscountsTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const uid = useId();
  const { datepicker } = useDatepicker();
  const discounts = useShopDiscounts(bot.id);
  return (
    <ItemsTable<ShopDiscount>
      path={`/${bot.id}/discounts`}
      query={discounts}
      blank={NEW_DISCOUNT}
      nameOf={(discount) => discount.code}
      titles={{
        add: 'pages.shop.addDiscount',
        edit: 'pages.shop.editDiscount',
        remove: 'pages.shop.deleteDiscount',
      }}
      columns={[
        { title: t('pages.shop.code'), dataIndex: 'code' },
        { title: '%', dataIndex: 'percent' },
        {
          title: t('pages.shop.used'),
          dataIndex: 'used',
          render: (used: number, d) => `${used} / ${d.maxUses || '∞'}`,
        },
        {
          title: t('pages.shop.expires'),
          dataIndex: 'expiresAt',
          render: (at: number) => (at ? IntlUtil.formatDate(at, datepicker) : t('unlimited')),
        },
      ]}
      fields={(draft, patch) => (
        <Form layout="vertical">
          <TextField
            id={`${uid}-code`}
            label={t('pages.shop.code')}
            required
            value={draft.code}
            onChange={(code) => patch({ code: code.toUpperCase() })}
          />
          <NumberField
            id={`${uid}-percent`}
            label={t('pages.shop.percent')}
            min={1}
            max={100}
            value={draft.percent}
            onChange={(percent) => patch({ percent })}
          />
          <NumberField
            id={`${uid}-max`}
            label={t('pages.shop.maxUses')}
            value={draft.maxUses}
            onChange={(maxUses) => patch({ maxUses })}
          />
          <Form.Item label={t('pages.shop.expires')} htmlFor={`${uid}-expires`}>
            <DateTimePicker
              id={`${uid}-expires`}
              value={draft.expiresAt ? dayjs(draft.expiresAt) : null}
              onChange={(next) => patch({ expiresAt: next?.valueOf() ?? 0 })}
            />
          </Form.Item>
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
