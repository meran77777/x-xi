import { z } from 'zod';

// Each side sends at its own uplinkCapacity, so an inbound's value caps the clients' downloads:
// xray-core's own 5/20 held them near 40 Mbit/s.
export const KcpStreamSettingsSchema = z.object({
  mtu: z.number().int().min(21).max(1460).default(1350),
  tti: z.number().int().min(10).max(100).default(20),
  uplinkCapacity: z.number().int().min(0).default(20),
  downlinkCapacity: z.number().int().min(0).default(100),
  cwndMultiplier: z.number().int().min(1).default(1),
  maxSendingWindow: z.number().int().min(0).default(2097152),
});
export type KcpStreamSettings = z.infer<typeof KcpStreamSettingsSchema>;
