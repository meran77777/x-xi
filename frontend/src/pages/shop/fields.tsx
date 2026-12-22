import type { ReactNode } from 'react';
import { Form, Input, InputNumber, Switch } from 'antd';

interface FieldProps<T> {
  id: string;
  label: string;
  hint?: ReactNode;
  value: T;
  onChange: (value: T) => void;
}

export function TextField({
  id,
  label,
  hint,
  value,
  onChange,
  required,
  rows,
}: FieldProps<string> & { required?: boolean; rows?: number }) {
  return (
    <Form.Item label={label} htmlFor={id} extra={hint} required={required}>
      {rows ? (
        <Input.TextArea
          id={id}
          rows={rows}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      ) : (
        <Input
          id={id}
          autoComplete="off"
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </Form.Item>
  );
}

export function NumberField({
  id,
  label,
  hint,
  value,
  onChange,
  min = 0,
  max,
}: FieldProps<number> & { min?: number; max?: number }) {
  return (
    <Form.Item label={label} htmlFor={id} extra={hint}>
      <InputNumber<number>
        id={id}
        min={min}
        max={max}
        precision={0}
        value={value}
        formatter={(v) => (v === undefined ? '' : Number(v).toLocaleString('en-US'))}
        parser={(v) => Number((v ?? '').replace(/,/g, '')) || 0}
        onChange={(v) => onChange(v ?? 0)}
        style={{ width: '100%' }}
      />
    </Form.Item>
  );
}

export function SwitchField({ id, label, value, onChange }: FieldProps<boolean>) {
  return (
    <Form.Item label={label} htmlFor={id}>
      <Switch id={id} checked={value} onChange={onChange} />
    </Form.Item>
  );
}
