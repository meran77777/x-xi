import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Modal, Select } from 'antd';

import { useAdminMutations, useAdminsQuery } from '@/api/queries/useAdmins';

interface AssignAdminModalProps {
  open: boolean;
  emails: string[];
  onClose: () => void;
  onAssigned: () => void;
}

export default function AssignAdminModal({
  open,
  emails,
  onClose,
  onAssigned,
}: AssignAdminModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { data: admins = [] } = useAdminsQuery(open);
  const { assign } = useAdminMutations();
  const [adminId, setAdminId] = useState<number>();

  async function submit() {
    if (adminId === undefined) return;
    const msg = await assign.mutateAsync({ id: adminId, emails });
    if (msg?.success) {
      onAssigned();
      onClose();
    }
  }

  return (
    <Modal
      open={open}
      title={`${t('pages.admins.assign')} (${emails.length})`}
      okText={t('save')}
      cancelText={t('cancel')}
      okButtonProps={{ disabled: adminId === undefined }}
      confirmLoading={assign.isPending}
      onOk={submit}
      onCancel={onClose}
    >
      <Form layout="vertical">
        <Form.Item label={t('pages.audit.admin')} htmlFor={`${uid}-admin`}>
          <Select
            id={`${uid}-admin`}
            value={adminId}
            onChange={setAdminId}
            options={[
              { value: 0, label: t('pages.admins.mainAdmin') },
              ...admins.map((a) => ({ value: a.id, label: a.username })),
            ]}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}
