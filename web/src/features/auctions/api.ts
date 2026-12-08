import { apiGet, apiPost } from '@/shared/api';
import type {
  AuctionDetailSnapshot,
  AuctionSummary,
  MyBidItem,
  OrderItem,
  PlaceBidResult,
  PriceCurvePoint,
} from '@/shared/api';

export type AuctionFilterStatus = 'ALL' | 'LIVE' | 'UPCOMING' | 'ENDED';

export interface ListAuctionsParams {
  status?: AuctionFilterStatus;
  q?: string;
  page?: number;
  pageSize?: number;
}

export interface ListAuctionsResponse {
  items: AuctionSummary[];
  total: number;
  page: number;
  page_size: number;
  server_now: string;
}

export interface HotAuctionsResponse {
  items: AuctionSummary[];
  source: 'redis_zset' | 'mysql_fallback';
  server_now: string;
}

export interface CreateAuctionInput {
  title: string;
  description: string;
  cover_media_id?: string;
  start_price: number;
  min_increment: number;
  starts_at?: string;
  end_at: string;
  enable_anti_snipe?: boolean;
  max_extend_seconds?: number;
}

export interface PlaceBidInput {
  amount: number;
  request_id?: string;
}

interface ItemsEnvelope<T> {
  items: T[];
}

interface CurveEnvelope {
  points: PriceCurvePoint[];
}

export function listAuctions(
  params: ListAuctionsParams = {},
  signal?: AbortSignal,
): Promise<ListAuctionsResponse> {
  const query = new URLSearchParams();
  if (params.status) query.set('status', params.status);
  if (params.q?.trim()) query.set('q', params.q.trim());
  if (params.page) query.set('page', String(params.page));
  if (params.pageSize) query.set('page_size', String(params.pageSize));

  const qs = query.toString();
  return apiGet<ListAuctionsResponse>(qs ? `/api/auctions?${qs}` : '/api/auctions', signal);
}

export function getHotAuctions(limit = 10, signal?: AbortSignal): Promise<HotAuctionsResponse> {
  return apiGet<HotAuctionsResponse>(`/api/auctions/hot?limit=${limit}`, signal);
}

export function getAuctionDetail(
  auctionId: string,
  signal?: AbortSignal,
): Promise<AuctionDetailSnapshot> {
  return apiGet<AuctionDetailSnapshot>(`/api/auctions/${encodeURIComponent(auctionId)}`, signal);
}

export async function getPriceCurve(
  auctionId: string,
  through?: number,
  signal?: AbortSignal,
): Promise<PriceCurvePoint[]> {
  const qs = through && through > 0 ? `?through=${through}` : '';
  const data = await apiGet<CurveEnvelope>(
    `/api/auctions/${encodeURIComponent(auctionId)}/curve${qs}`,
    signal,
  );
  return data.points;
}

export function createAuction(input: CreateAuctionInput): Promise<AuctionDetailSnapshot> {
  return apiPost<AuctionDetailSnapshot>('/api/auctions', input);
}

export function placeBid(auctionId: string, input: PlaceBidInput): Promise<PlaceBidResult> {
  const payload = {
    amount: input.amount,
    request_id: input.request_id ?? crypto.randomUUID(),
  };
  return apiPost<PlaceBidResult>(`/api/auctions/${encodeURIComponent(auctionId)}/bids`, payload);
}

export async function listMyAuctions(signal?: AbortSignal): Promise<AuctionSummary[]> {
  const data = await apiGet<ItemsEnvelope<AuctionSummary>>('/api/me/auctions', signal);
  return data.items;
}

export async function listMyBids(signal?: AbortSignal): Promise<MyBidItem[]> {
  const data = await apiGet<ItemsEnvelope<MyBidItem>>('/api/me/bids', signal);
  return data.items;
}

export async function listMyOrders(signal?: AbortSignal): Promise<OrderItem[]> {
  const data = await apiGet<ItemsEnvelope<OrderItem>>('/api/me/orders', signal);
  return data.items;
}
