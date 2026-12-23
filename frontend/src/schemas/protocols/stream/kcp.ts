import { z } from 'zod';

// uplinkCapacity is this side's send rate, and mKCP hardly slows down on a weaker link: keep it low.
// downlinkCapacity is the receive window; 100 holds all 2 MB a peer may have in flight.
export const KcpStreamSettingsSchema = z.object({
  mtu: z.number().int().min(21).max(1460).default(1350),
  tti: z.number().int().min(10).max(100).default(20),
  uplinkCapacity: z.number().int().min(0).default(5),
  downlinkCapacity: z.number().int().min(0).default(100),
  cwndMultiplier: z.number().int().min(1).default(1),
  maxSendingWindow: z.number().int().min(0).default(2097152),
});
export type KcpStreamSettings = z.infer<typeof KcpStreamSettingsSchema>;
