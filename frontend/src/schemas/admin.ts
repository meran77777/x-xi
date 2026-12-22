import { z } from 'zod';

const numberList = z
  .array(z.number())
  .nullish()
  .transform((v) => v ?? []);

export const AdminSchema = z.object({
  id: z.number(),
  username: z.string(),
  disabled: z.boolean(),
  permissions: z.array(z.string()),
  inboundIds: numberList,
  clientCount: z.number(),
});
export const AdminListSchema = z.array(AdminSchema);
export type Admin = z.infer<typeof AdminSchema>;

export const AuditLogSchema = z.object({
  id: z.number(),
  at: z.number(),
  userId: z.number(),
  username: z.string(),
  via: z.string(),
  token: z.string(),
  ip: z.string(),
  action: z.string(),
  target: z.string(),
  success: z.boolean(),
  message: z.string(),
  changes: z.array(z.object({ path: z.string(), old: z.string(), new: z.string() })),
  request: z.string(),
});
export const AuditLogPageSchema = z.object({
  items: z.array(AuditLogSchema),
  total: z.number(),
  page: z.number(),
  pageSize: z.number(),
});
export type AuditLogEntry = z.infer<typeof AuditLogSchema>;
