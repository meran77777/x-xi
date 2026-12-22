import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Form, Input, Progress, Typography } from 'antd';

import { useShopChange } from '@/api/queries/useShop';
import type { ShopBot } from '@/schemas/shop';

export default function BroadcastTab({ bot }: { bot: ShopBot }) {
  const { t } = useTranslation();
  const uid = useId();
  const change = useShopChange();
  const [text, setText] = useState('');
  const progress = bot.status.broadcast;
  const finished = progress ? progress.sent + progress.failed : 0;
  const sending = !!progress && finished < progress.total;

  async function send() {
    const msg = await change.mutateAsync({ path: `/${bot.id}/broadcast`, body: { text } });
    if (msg?.success) setText('');
  }
  return (
    <Form layout="vertical" style={{ maxWidth: 640 }}>
      <Form.Item
        label={t('pages.shop.broadcast')}
        htmlFor={`${uid}-text`}
        extra={t('pages.shop.broadcastHint')}
      >
        <Input.TextArea
          id={`${uid}-text`}
          rows={6}
          maxLength={4000}
          showCount
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      </Form.Item>
      <Button
        type="primary"
        disabled={!text.trim() || !bot.status.running || sending}
        loading={change.isPending}
        onClick={send}
      >
        {t('pages.shop.broadcastSend')}
      </Button>
      {progress && progress.total > 0 && (
        <div style={{ marginTop: 16 }}>
          <Progress percent={Math.round((finished / progress.total) * 100)} />
          <Typography.Text type="secondary">
            {t('pages.shop.broadcastProgress', {
              sent: progress.sent,
              total: progress.total,
              failed: progress.failed,
            })}
          </Typography.Text>
        </div>
      )}
    </Form>
  );
}
