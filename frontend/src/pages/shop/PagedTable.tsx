import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Input, Select, Space, Table } from 'antd';
import type { TableColumnsType } from 'antd';
import { SearchOutlined } from '@ant-design/icons';

import type { ShopFilter } from '@/api/queries/useShop';
import LoadError from './LoadError';

/** The filter of one list; changing anything but the page goes back to the first one. */
export function useShopFilter(initial: Partial<ShopFilter> = {}) {
  const [filter, setFilter] = useState<ShopFilter>({ page: 1, pageSize: 25, ...initial });
  const patch = (change: Partial<ShopFilter>) =>
    setFilter((prev) => ({ ...prev, page: 1, ...change }));
  return { filter, patch };
}

interface PagedTableProps<T> {
  query: {
    data?: { items: T[]; total: number };
    error: Error | null;
    isPending: boolean;
    isLoadingError: boolean;
    refetch: () => unknown;
  };
  filter: ShopFilter;
  patch: (change: Partial<ShopFilter>) => void;
  columns: TableColumnsType<T>;
  statuses?: { value: string; label: ReactNode }[];
  searchable?: boolean;
}

export default function PagedTable<T extends { id: number }>({
  query,
  filter,
  patch,
  columns,
  statuses,
  searchable = true,
}: PagedTableProps<T>) {
  const { t } = useTranslation();
  if (query.isLoadingError) return <LoadError query={query} />;
  return (
    <>
      <Space wrap style={{ marginBottom: 12 }}>
        {searchable && (
          <Input
            allowClear
            prefix={<SearchOutlined aria-hidden />}
            placeholder={t('search')}
            aria-label={t('search')}
            value={filter.search ?? ''}
            onChange={(e) => patch({ search: e.target.value })}
            style={{ width: 240 }}
          />
        )}
        {statuses && (
          <Select
            aria-label={t('status')}
            value={filter.status ?? ''}
            onChange={(status) => patch({ status })}
            style={{ minWidth: 180 }}
            options={[{ value: '', label: t('all') }, ...statuses]}
          />
        )}
      </Space>
      <Table
        size="small"
        rowKey="id"
        loading={query.isPending}
        columns={columns}
        dataSource={query.data?.items}
        scroll={{ x: 'max-content' }}
        pagination={{
          current: filter.page,
          pageSize: filter.pageSize,
          total: query.data?.total,
          onChange: (page, pageSize) =>
            patch({ page: pageSize === filter.pageSize ? page : 1, pageSize }),
        }}
      />
    </>
  );
}
