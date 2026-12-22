import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';
import { keys } from '@/api/queryKeys';
import { AdminListSchema, type Admin } from '@/schemas/admin';

const JSON_HEADERS = {
  headers: { 'Content-Type': 'application/json' },
} as const;

export interface AdminPayload {
  username: string;
  password: string;
  disabled: boolean;
  permissions: string[];
  inboundIds: number[];
}

async function fetchAdmins(): Promise<Admin[]> {
  const msg = await HttpUtil.get('/panel/api/admins/list', undefined, {
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to load admins');
  return parseMsg(msg, AdminListSchema, 'admins/list').obj ?? [];
}

export function useAdminsQuery(enabled = true) {
  return useQuery({
    queryKey: keys.admins.list(),
    queryFn: fetchAdmins,
    enabled,
  });
}

export function useAdminMutations() {
  const queryClient = useQueryClient();
  const refresh = (msg: { success?: boolean }) => {
    if (!msg?.success) return;
    void queryClient.invalidateQueries({ queryKey: keys.admins.root() });
    void queryClient.invalidateQueries({ queryKey: keys.clients.root() });
  };
  const save = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: AdminPayload }) =>
      HttpUtil.post(
        id ? `/panel/api/admins/update/${id}` : '/panel/api/admins/add',
        payload,
        JSON_HEADERS,
      ),
    onSuccess: refresh,
  });
  const remove = useMutation({
    mutationFn: (id: number) => HttpUtil.post(`/panel/api/admins/del/${id}`),
    onSuccess: refresh,
  });
  const assign = useMutation({
    mutationFn: ({ id, emails }: { id: number; emails: string[] }) =>
      HttpUtil.post(`/panel/api/admins/assignClients/${id}`, { emails }, JSON_HEADERS),
    onSuccess: refresh,
  });
  return { save, remove, assign };
}
