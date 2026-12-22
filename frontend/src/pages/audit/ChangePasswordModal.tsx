import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Input, Modal } from 'antd';

import { HttpUtil } from '@/utils';

const MIN_PASSWORD = 8;

export default function ChangePasswordModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const uid = useId();
  const [oldPassword, setOldPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [saving, setSaving] = useState(false);

  async function submit() {
    setSaving(true);
    const msg = await HttpUtil.post(
      '/panel/api/account/password',
      { oldPassword, newPassword },
      { headers: { 'Content-Type': 'application/json' } },
    );
    setSaving(false);
    if (msg?.success) onClose();
  }

  return (
    <Modal
      open={open}
      title={t('pages.admins.changePassword')}
      okText={t('save')}
      cancelText={t('cancel')}
      okButtonProps={{
        disabled: !oldPassword || newPassword.length < MIN_PASSWORD,
      }}
      confirmLoading={saving}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Form.Item label={t('pages.admins.oldPassword')} htmlFor={`${uid}-old`}>
          <Input.Password
            id={`${uid}-old`}
            autoComplete="current-password"
            value={oldPassword}
            onChange={(e) => setOldPassword(e.target.value)}
          />
        </Form.Item>
        <Form.Item
          label={t('pages.admins.newPassword')}
          htmlFor={`${uid}-new`}
          extra={t('pages.admins.passwordRule')}
        >
          <Input.Password
            id={`${uid}-new`}
            autoComplete="new-password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}
