import { Typography } from 'antd';

interface MoneyProps {
  amount: number;
  signed?: boolean;
}

/** A toman amount; signed colors money in and money out. */
export default function Money({ amount, signed = false }: MoneyProps) {
  const tone = amount < 0 ? 'danger' : 'success';
  return (
    <Typography.Text
      type={signed && amount !== 0 ? tone : undefined}
      // The minus sign must stay in front of the digits on a right-to-left page.
      style={{ direction: 'ltr', unicodeBidi: 'isolate', whiteSpace: 'nowrap' }}
    >
      {amount.toLocaleString('en-US')}
    </Typography.Text>
  );
}
