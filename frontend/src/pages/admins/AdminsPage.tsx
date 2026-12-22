import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Layout,
  Modal,
  Result,
  Space,
  Table,
  Tag,
  message,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';

import { useAdminMutations, useAdminsQuery } from '@/api/queries/useAdmins';
import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import { setMessageInstance } from '@/utils/messageBus';
import type { Admin } from '@/schemas/admin';
import AdminFormModal from './AdminFormModal';

export default function AdminsPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [modal, modalContextHolder] = Modal.useModal();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => setMessageInstance(messageApi), [messageApi]);
  const admins = useAdminsQuery();
  const { remove } = useAdminMutations();
  const [form, setForm] = useState<{
    session: number;
    open: boolean;
    admin: Admin | null;
  }>({
    session: 0,
    open: false,
    admin: null,
  });
  const openForm = (admin: Admin | null) =>
    setForm((prev) => ({ session: prev.session + 1, open: true, admin }));

  const confirmDelete = (admin: Admin) =>
    modal.confirm({
      title: t('pages.admins.deleteConfirm', { name: admin.username }),
      content: t('pages.admins.deleteHint'),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: () => remove.mutateAsync(admin.id),
    });

  const columns: TableColumnsType<Admin> = [
    {
      title: t('pages.clients.actions'),
      key: 'actions',
      width: 100,
      render: (_v, admin) => (
        <Space size={0}>
          <Button
            type="text"
            icon={<EditOutlined aria-hidden />}
            aria-label={`${t('edit')}: ${admin.username}`}
            onClick={() => openForm(admin)}
          />
          <Button
            type="text"
            danger
            icon={<DeleteOutlined aria-hidden />}
            aria-label={`${t('delete')}: ${admin.username}`}
            onClick={() => confirmDelete(admin)}
          />
        </Space>
      ),
    },
    { title: t('username'), dataIndex: 'username' },
    {
      title: t('status'),
      dataIndex: 'disabled',
      render: (disabled: boolean) => (
        <Tag color={disabled ? 'red' : 'green'}>{t(disabled ? 'disabled' : 'enabled')}</Tag>
      ),
    },
    { title: t('clients'), dataIndex: 'clientCount' },
    {
      title: t('pages.admins.inbounds'),
      dataIndex: 'inboundIds',
      render: (ids: number[]) => ids.length,
    },
  ];

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      {modalContextHolder}
      <Layout className={`admins-page${isDark ? ' is-dark' : ''}${isUltra ? ' is-ultra' : ''}`}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Card
              size="small"
              title={
                <Button
                  type="primary"
                  icon={<PlusOutlined aria-hidden />}
                  onClick={() => openForm(null)}
                >
                  {t('pages.admins.add')}
                </Button>
              }
            >
              <Alert type="info" title={t('pages.admins.intro')} style={{ marginBottom: 12 }} />
              {admins.isLoadingError ? (
                <Result
                  status="error"
                  title={t('somethingWentWrong')}
                  subTitle={admins.error.message}
                  extra={<Button onClick={() => admins.refetch()}>{t('refresh')}</Button>}
                />
              ) : (
                <Table
                  size="small"
                  rowKey="id"
                  loading={admins.isPending}
                  columns={columns}
                  dataSource={admins.data}
                  pagination={false}
                  scroll={{ x: 'max-content' }}
                />
              )}
            </Card>
          </Layout.Content>
        </Layout>
        <AdminFormModal
          key={form.session}
          open={form.open}
          admin={form.admin}
          onClose={() => setForm((prev) => ({ ...prev, open: false }))}
        />
      </Layout>
    </ConfigProvider>
  );
}
