import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Checkbox, Form, Input, Modal, Select, Switch } from 'antd';

import { useAdminMutations } from '@/api/queries/useAdmins';
import { useInboundOptions } from '@/api/queries/useInboundOptions';
import { selectTagRender } from '@/components/form';
import { formatInboundLabel } from '@/lib/inbounds/label';
import { ADMIN_PERMISSIONS, type AdminPermission } from '@/lib/admin/access';
import type { Admin } from '@/schemas/admin';

const PERMISSION_LABELS: Record<AdminPermission, string> = {
  'client.create': 'pages.admins.permCreate',
  'client.edit': 'pages.admins.permEdit',
  'client.reset': 'pages.admins.permReset',
  'client.delete': 'pages.admins.permDelete',
  'shop.bots': 'pages.admins.permShop',
};

const MIN_PASSWORD = 8;

interface AdminFormModalProps {
  open: boolean;
  admin: Admin | null;
  onClose: () => void;
}

export default function AdminFormModal({ open, admin, onClose }: AdminFormModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { save } = useAdminMutations();
  const { data: inbounds = [] } = useInboundOptions();
  const [username, setUsername] = useState(admin?.username ?? '');
  const [password, setPassword] = useState('');
  const [enabled, setEnabled] = useState(!admin?.disabled);
  const [permissions, setPermissions] = useState<string[]>(
    admin?.permissions ?? [...ADMIN_PERMISSIONS],
  );
  const [inboundIds, setInboundIds] = useState<number[]>(admin?.inboundIds ?? []);

  const passwordOk = password.length >= MIN_PASSWORD || (!!admin && password === '');

  async function submit() {
    const msg = await save.mutateAsync({
      id: admin?.id ?? 0,
      payload: {
        username: username.trim(),
        password,
        disabled: !enabled,
        permissions,
        inboundIds,
      },
    });
    if (msg?.success) onClose();
  }

  return (
    <Modal
      open={open}
      title={t(admin ? 'pages.admins.edit' : 'pages.admins.add')}
      okText={t('save')}
      cancelText={t('cancel')}
      okButtonProps={{ disabled: !username.trim() || !passwordOk }}
      confirmLoading={save.isPending}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Form.Item label={t('username')} htmlFor={`${uid}-username`} required>
          <Input
            id={`${uid}-username`}
            value={username}
            autoComplete="off"
            onChange={(e) => setUsername(e.target.value)}
          />
        </Form.Item>
        <Form.Item
          label={t('password')}
          htmlFor={`${uid}-password`}
          required={!admin}
          extra={t(admin ? 'pages.admins.passwordKeep' : 'pages.admins.passwordRule')}
        >
          <Input.Password
            id={`${uid}-password`}
            value={password}
            autoComplete="new-password"
            onChange={(e) => setPassword(e.target.value)}
          />
        </Form.Item>
        <Form.Item label={t('pages.admins.permissions')}>
          <Checkbox.Group
            value={permissions}
            onChange={setPermissions}
            options={ADMIN_PERMISSIONS.map((p) => ({
              value: p,
              label: t(PERMISSION_LABELS[p]),
            }))}
            style={{ display: 'grid', gap: 8 }}
          />
        </Form.Item>
        <Form.Item label={t('pages.admins.inbounds')} htmlFor={`${uid}-inbounds`}>
          <Select
            id={`${uid}-inbounds`}
            mode="multiple"
            tagRender={selectTagRender}
            value={inboundIds}
            onChange={setInboundIds}
            options={inbounds.map((ib) => ({
              value: ib.id,
              label: formatInboundLabel(ib.tag, ib.remark),
            }))}
            showSearch={{ optionFilterProp: 'label' }}
          />
        </Form.Item>
        <Form.Item label={t('enable')} htmlFor={`${uid}-enabled`} style={{ marginBottom: 0 }}>
          <Switch id={`${uid}-enabled`} checked={enabled} onChange={setEnabled} />
        </Form.Item>
      </Form>
    </Modal>
  );
}
