import { apiGet, apiPost } from '@/shared/api';
import type { WalletOverview } from '@/shared/api';

export function getWalletOverview(signal?: AbortSignal): Promise<WalletOverview> {
  return apiGet<WalletOverview>('/api/wallet', signal);
}

export function topUpWallet(amountFen: number): Promise<WalletOverview> {
  return apiPost<WalletOverview>('/api/wallet/topup', { amount: amountFen });
}
