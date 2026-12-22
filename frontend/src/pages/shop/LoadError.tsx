import { useTranslation } from 'react-i18next';
import { Button, Result } from 'antd';

interface LoadErrorProps {
  query: { error: Error | null; refetch: () => unknown };
}

export default function LoadError({ query }: LoadErrorProps) {
  const { t } = useTranslation();
  return (
    <Result
      status="error"
      title={t('somethingWentWrong')}
      subTitle={query.error?.message}
      extra={<Button onClick={() => query.refetch()}>{t('refresh')}</Button>}
    />
  );
}
