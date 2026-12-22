import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Modal, Segmented, Select, Tabs } from 'antd';

import { useInboundOptions } from '@/api/queries/useInboundOptions';
import { saveBotPath, useShopChange } from '@/api/queries/useShop';
import { selectTagRender } from '@/components/form';
import { formatInboundLabel } from '@/lib/inbounds/label';
import type { ShopBot, ShopBotSettings } from '@/schemas/shop';
import { NumberField, SwitchField, TextField } from './fields';

interface BotModalProps {
  open: boolean;
  bot: ShopBot | null;
  onSaved: (id: number) => void;
  onClose: () => void;
}

const NEW_BOT: ShopBotSettings = {
  id: 0,
  name: '',
  token: '',
  enabled: true,
  language: 'fa',
  operatorChats: '',
  inboundIds: [],
  clientPrefix: '',
  limitIp: 0,
  welcome: '',
  help: '',
  support: '',
  channel: '',
  cardNumber: '',
  cardHolder: '',
  zarinpalKey: '',
  zarinpalCallback: '',
  nowpaymentsKey: '',
  cryptoCurrency: '',
  usdRate: 0,
  testMB: 0,
  testHours: 0,
  referralPercent: 0,
};

function settingsOf({ ownerId: _o, ownerName: _n, status: _s, ...settings }: ShopBot) {
  return settings;
}

type KeysOf<T> = {
  [K in keyof ShopBotSettings]: ShopBotSettings[K] extends T ? K : never;
}[keyof ShopBotSettings];

export default function BotModal({ open, bot, onSaved, onClose }: BotModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const change = useShopChange();
  const { data: inbounds = [] } = useInboundOptions();
  const [draft, setDraft] = useState<ShopBotSettings>(() => (bot ? settingsOf(bot) : NEW_BOT));
  const patch = (next: Partial<ShopBotSettings>) => setDraft((prev) => ({ ...prev, ...next }));

  async function submit() {
    const msg = await change.mutateAsync({ path: saveBotPath(draft), body: draft });
    if (!msg?.success) return;
    onSaved(draft.id || ((msg.obj as { id?: number } | null)?.id ?? 0));
    onClose();
  }

  const text = (
    key: KeysOf<string>,
    label: string,
    extra: { hint?: string; required?: boolean; rows?: number } = {},
  ) => (
    <TextField
      id={`${uid}-${key}`}
      label={label}
      value={draft[key]}
      onChange={(value) => patch({ [key]: value })}
      {...extra}
    />
  );
  const number = (key: KeysOf<number>, label: string, max?: number) => (
    <NumberField
      id={`${uid}-${key}`}
      label={label}
      max={max}
      value={draft[key]}
      onChange={(value) => patch({ [key]: value })}
    />
  );
  const secretHint = t('pages.shop.secretHint');

  const general = (
    <>
      <SwitchField
        id={`${uid}-enabled`}
        label={t('enable')}
        value={draft.enabled}
        onChange={(enabled) => patch({ enabled })}
      />
      {text('name', t('pages.shop.name'), { required: true })}
      {text('token', t('pages.shop.token'), { hint: t('pages.shop.tokenHint'), required: true })}
      {text('operatorChats', t('pages.shop.operators'), {
        hint: t('pages.shop.operatorsHint'),
        required: true,
      })}
      <Form.Item label={t('pages.shop.inbounds')} htmlFor={`${uid}-inbounds`} required>
        <Select
          id={`${uid}-inbounds`}
          mode="multiple"
          tagRender={selectTagRender}
          value={draft.inboundIds}
          onChange={(inboundIds) => patch({ inboundIds })}
          options={inbounds.map((ib) => ({
            value: ib.id,
            label: formatInboundLabel(ib.tag, ib.remark),
          }))}
        />
      </Form.Item>
      <Form.Item label={t('pages.shop.language')}>
        <Segmented
          aria-label={t('pages.shop.language')}
          value={draft.language}
          onChange={(language) => patch({ language })}
          options={[
            { value: 'fa', label: 'فارسی' },
            { value: 'en', label: 'English' },
          ]}
        />
      </Form.Item>
      {text('clientPrefix', t('pages.shop.clientPrefix'))}
      {number('limitIp', t('pages.shop.limitIp'))}
    </>
  );
  const payment = (
    <>
      {text('cardNumber', t('pages.shop.cardNumber'))}
      {text('cardHolder', t('pages.shop.cardHolder'))}
      {text('zarinpalKey', t('pages.shop.zarinpalKey'), { hint: secretHint })}
      {text('zarinpalCallback', t('pages.shop.zarinpalCallback'), {
        hint: t('pages.shop.zarinpalCallbackHint'),
      })}
      {text('nowpaymentsKey', t('pages.shop.nowpaymentsKey'), { hint: secretHint })}
      {text('cryptoCurrency', t('pages.shop.cryptoCurrency'), { hint: 'usdttrc20, trx, ltc, btc' })}
      {number('usdRate', t('pages.shop.usdRate'))}
    </>
  );
  const extras = (
    <>
      {text('welcome', t('pages.shop.welcome'), { rows: 3 })}
      {text('help', t('pages.shop.help'), { rows: 3 })}
      {text('support', t('pages.shop.support'))}
      {text('channel', t('pages.shop.channel'), { hint: t('pages.shop.channelHint') })}
      {number('testMB', t('pages.shop.testMB'))}
      {number('testHours', t('pages.shop.testHours'))}
      {number('referralPercent', t('pages.shop.referralPercent'), 100)}
    </>
  );

  return (
    <Modal
      open={open}
      title={t(bot ? 'pages.shop.editBot' : 'pages.shop.addBot')}
      okText={t('save')}
      cancelText={t('cancel')}
      okButtonProps={{ disabled: !draft.name.trim() || !draft.token.trim() }}
      confirmLoading={change.isPending}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Tabs
          items={[
            { key: 'general', label: t('pages.shop.general'), children: general },
            { key: 'payment', label: t('pages.shop.payment'), children: payment },
            { key: 'extras', label: t('pages.shop.extras'), children: extras },
          ]}
        />
      </Form>
    </Modal>
  );
}
