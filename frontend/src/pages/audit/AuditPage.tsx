import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Button,
  Card,
  Checkbox,
  ConfigProvider,
  Input,
  Layout,
  Result,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  message,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { LockOutlined, SearchOutlined } from '@ant-design/icons';
import { keepPreviousData, useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { useAdminsQuery } from '@/api/queries/useAdmins';
import { LazyMount } from '@/components/utility';
import { useDatepicker } from '@/hooks/useDatepicker';
import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import { isRestrictedAdmin } from '@/lib/admin/access';
import { AuditLogPageSchema, type AuditLogEntry } from '@/schemas/admin';
import { HttpUtil, IntlUtil } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { parseMsg } from '@/utils/zodValidate';
import ChangePasswordModal from './ChangePasswordModal';

interface AuditFilter {
  page: number;
  pageSize: number;
  userId: number;
  search: string;
  failed: boolean;
}

async function fetchAudit(filter: AuditFilter) {
  const msg = await HttpUtil.get('/panel/api/audit/list', filter, {
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to load the activity log');
  return parseMsg(msg, AuditLogPageSchema, 'audit/list').obj;
}

function AuditDetails({ entry }: { entry: AuditLogEntry }) {
  const { t } = useTranslation();
  return (
    <div style={{ display: 'grid', gap: 8, width: 0, minWidth: '100%' }}>
      {entry.message && <Typography.Text type="danger">{entry.message}</Typography.Text>}
      {entry.changes.length > 0 && (
        <div>
          <Typography.Text strong>{t('pages.audit.changes')}</Typography.Text>
          {entry.changes.map((change) => (
            <div key={change.path} dir="ltr" style={{ overflowWrap: 'anywhere' }}>
              <Typography.Text code>{change.path}</Typography.Text>{' '}
              <Typography.Text delete type="secondary">
                {change.old || '—'}
              </Typography.Text>
              {' → '}
              <Typography.Text>{change.new || '—'}</Typography.Text>
            </div>
          ))}
        </div>
      )}
      {entry.request && (
        <div>
          <Typography.Text strong>{t('pages.audit.request')}</Typography.Text>
          <div dir="ltr" style={{ overflowWrap: 'anywhere', fontFamily: 'monospace' }}>
            {entry.request}
          </div>
        </div>
      )}
    </div>
  );
}

export default function AuditPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { datepicker } = useDatepicker();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => setMessageInstance(messageApi), [messageApi]);
  const restricted = isRestrictedAdmin();
  const admins = useAdminsQuery(!restricted);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [filter, setFilter] = useState<AuditFilter>({
    page: 1,
    pageSize: 25,
    userId: 0,
    search: '',
    failed: false,
  });
  const patch = (change: Partial<AuditFilter>) =>
    setFilter((prev) => ({ ...prev, page: 1, ...change }));

  const log = useQuery({
    queryKey: keys.audit.list(filter),
    queryFn: () => fetchAudit(filter),
    placeholderData: keepPreviousData,
    // Every admin adds rows at any time and nothing pushes them.
    staleTime: 0,
  });

  const columns: TableColumnsType<AuditLogEntry> = [
    {
      title: t('pages.audit.time'),
      dataIndex: 'at',
      render: (at: number) => IntlUtil.formatDate(at, datepicker),
    },
    {
      title: t('pages.audit.admin'),
      dataIndex: 'username',
      render: (username: string, row) => (
        <>
          {username} {row.via === 'token' && <Tag color="blue">API: {row.token}</Tag>}
          {row.via === 'bot' && <Tag color="cyan">Telegram: {row.token}</Tag>}
        </>
      ),
    },
    {
      title: t('pages.audit.action'),
      dataIndex: 'action',
      render: (action: string) => (
        <Typography.Text code dir="ltr">
          {action}
        </Typography.Text>
      ),
    },
    {
      title: t('pages.audit.target'),
      dataIndex: 'target',
      render: (target: string) => (
        <div style={{ maxWidth: 320, overflowWrap: 'anywhere' }}>{target || '—'}</div>
      ),
    },
    {
      title: t('status'),
      dataIndex: 'success',
      render: (ok: boolean) => <Tag color={ok ? 'green' : 'red'}>{t(ok ? 'success' : 'fail')}</Tag>,
    },
    { title: 'IP', dataIndex: 'ip' },
  ];

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <Layout className={`audit-page${isDark ? ' is-dark' : ''}${isUltra ? ' is-ultra' : ''}`}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Card
              size="small"
              title={t('menu.audit')}
              extra={
                restricted && (
                  <Button icon={<LockOutlined aria-hidden />} onClick={() => setPasswordOpen(true)}>
                    {t('pages.admins.changePassword')}
                  </Button>
                )
              }
            >
              <Space wrap style={{ marginBottom: 12 }}>
                <Input
                  allowClear
                  prefix={<SearchOutlined aria-hidden />}
                  placeholder={t('search')}
                  aria-label={t('search')}
                  value={filter.search}
                  onChange={(e) => patch({ search: e.target.value })}
                  style={{ width: 240 }}
                />
                {!restricted && (
                  <Select
                    aria-label={t('pages.audit.admin')}
                    value={filter.userId}
                    onChange={(userId) => patch({ userId })}
                    style={{ minWidth: 160 }}
                    options={[
                      { value: 0, label: t('all') },
                      ...(admins.data ?? []).map((a) => ({
                        value: a.id,
                        label: a.username,
                      })),
                    ]}
                  />
                )}
                <Checkbox
                  checked={filter.failed}
                  onChange={(e) => patch({ failed: e.target.checked })}
                >
                  {t('pages.audit.failedOnly')}
                </Checkbox>
              </Space>
              {log.isLoadingError ? (
                <Result
                  status="error"
                  title={t('somethingWentWrong')}
                  subTitle={log.error.message}
                  extra={<Button onClick={() => log.refetch()}>{t('refresh')}</Button>}
                />
              ) : (
                <Table
                  size="small"
                  rowKey="id"
                  loading={log.isPending}
                  columns={columns}
                  dataSource={log.data?.items}
                  scroll={{ x: 'max-content' }}
                  expandable={{
                    expandedRowRender: (entry) => <AuditDetails entry={entry} />,
                    rowExpandable: (entry) =>
                      !!(entry.message || entry.request || entry.changes.length),
                  }}
                  pagination={{
                    current: filter.page,
                    pageSize: filter.pageSize,
                    total: log.data?.total,
                    onChange: (page, pageSize) =>
                      patch({
                        page: pageSize === filter.pageSize ? page : 1,
                        pageSize,
                      }),
                  }}
                />
              )}
            </Card>
          </Layout.Content>
        </Layout>
        <LazyMount when={passwordOpen}>
          <ChangePasswordModal open={passwordOpen} onClose={() => setPasswordOpen(false)} />
        </LazyMount>
      </Layout>
    </ConfigProvider>
  );
}
