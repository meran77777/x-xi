import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Modal, Space, Table, Tag } from 'antd';
import type { TableColumnsType } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';

import { useShopChange } from '@/api/queries/useShop';
import LoadError from './LoadError';

interface Item {
  id: number;
  enabled: boolean;
}

interface ItemsTableProps<T extends Item> {
  path: string;
  query: {
    data?: T[];
    error: Error | null;
    isPending: boolean;
    isLoadingError: boolean;
    refetch: () => unknown;
  };
  columns: TableColumnsType<T>;
  blank: T;
  nameOf: (item: T) => string;
  titles: { add: string; edit: string; remove: string };
  fields: (draft: T, patch: (change: Partial<T>) => void) => ReactNode;
}

/** A short list of the bot with its add, edit and delete dialogs. */
export default function ItemsTable<T extends Item>({
  path,
  query,
  columns,
  blank,
  nameOf,
  titles,
  fields,
}: ItemsTableProps<T>) {
  const { t } = useTranslation();
  const [modal, modalContextHolder] = Modal.useModal();
  const change = useShopChange();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(blank);
  const edit = (item: T) => {
    setDraft(item);
    setOpen(true);
  };
  async function submit() {
    const msg = await change.mutateAsync({
      path: draft.id ? `${path}/update/${draft.id}` : `${path}/add`,
      body: draft,
    });
    if (msg?.success) setOpen(false);
  }
  const confirmDelete = (item: T) =>
    modal.confirm({
      title: t(titles.remove, { name: nameOf(item) }),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: () => change.mutateAsync({ path: `${path}/del/${item.id}` }),
    });

  if (query.isLoadingError) return <LoadError query={query} />;
  return (
    <>
      {modalContextHolder}
      <Button
        type="primary"
        icon={<PlusOutlined aria-hidden />}
        onClick={() => edit(blank)}
        style={{ marginBottom: 12 }}
      >
        {t(titles.add)}
      </Button>
      <Table<T>
        size="small"
        rowKey="id"
        loading={query.isPending}
        dataSource={query.data}
        pagination={false}
        scroll={{ x: 'max-content' }}
        columns={[
          ...columns,
          {
            title: t('status'),
            key: 'enabled',
            render: (_v, item) => (
              <Tag color={item.enabled ? 'green' : 'red'}>
                {t(item.enabled ? 'enabled' : 'disabled')}
              </Tag>
            ),
          },
          {
            title: t('pages.clients.actions'),
            key: 'actions',
            render: (_v, item) => (
              <Space size={0}>
                <Button
                  type="text"
                  icon={<EditOutlined aria-hidden />}
                  aria-label={`${t('edit')}: ${nameOf(item)}`}
                  onClick={() => edit(item)}
                />
                <Button
                  type="text"
                  danger
                  icon={<DeleteOutlined aria-hidden />}
                  aria-label={`${t('delete')}: ${nameOf(item)}`}
                  onClick={() => confirmDelete(item)}
                />
              </Space>
            ),
          },
        ]}
      />
      <Modal
        open={open}
        title={t(draft.id ? titles.edit : titles.add)}
        okText={t('save')}
        cancelText={t('cancel')}
        okButtonProps={{ disabled: !nameOf(draft).trim() }}
        confirmLoading={change.isPending}
        onOk={submit}
        onCancel={() => setOpen(false)}
      >
        {fields(draft, (next) => setDraft((prev) => ({ ...prev, ...next })))}
      </Modal>
    </>
  );
}
