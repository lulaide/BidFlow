import type { AuctionStatus, BidItem } from './types';

export interface BidPlacedEvent {
  auction_id: string;
  seq: number;
  version: number;
  bid: BidItem;
  current_price: number;
  next_min_bid: number;
  bid_count: number;
  end_at: string;
  extended: boolean;
}

export interface AuctionSoldEvent {
  auction_id: string;
  seq: number;
  version: number;
  status: AuctionStatus;
  order_id: string;
  final_price: number;
  winner_public_id: string;
  winner_nickname: string;
  settled_at: string;
}

export interface AuctionUnsoldEvent {
  auction_id: string;
  seq: number;
  version: number;
  status: AuctionStatus;
  settled_at: string;
}

export type SSEConnectionStatus = 'connecting' | 'live' | 'reconnecting';

export interface AuctionStreamHandlers {
  afterSeq?: number;
  onStatusChange?: (status: SSEConnectionStatus) => void;
  onBidPlaced?: (event: BidPlacedEvent) => void;
  onAuctionSold?: (event: AuctionSoldEvent) => void;
  onAuctionUnsold?: (event: AuctionUnsoldEvent) => void;
  onResync?: (reason: string) => void;
}

// subscribeAuctionEvents 使用原生 EventSource 订阅场次 SSE 流，并按 seq 严格去重。
export function subscribeAuctionEvents(
  auctionId: string,
  handlers: AuctionStreamHandlers,
): () => void {
  let lastSeq = handlers.afterSeq ?? 0;
  const query = lastSeq > 0 ? `?after=${lastSeq}` : '';
  const url = `/api/auctions/${encodeURIComponent(auctionId)}/events${query}`;

  handlers.onStatusChange?.('connecting');
  const source = new EventSource(url, { withCredentials: true });

  source.onopen = () => {
    handlers.onStatusChange?.('live');
  };

  source.onerror = () => {
    handlers.onStatusChange?.('reconnecting');
  };

  const acceptSeq = (seq: number): boolean => {
    if (seq > 0 && seq <= lastSeq) {
      return false;
    }
    if (seq > lastSeq) {
      lastSeq = seq;
    }
    return true;
  };

  source.addEventListener('BID_PLACED', (raw) => {
    const data = safeJSON<BidPlacedEvent>((raw as MessageEvent<string>).data);
    if (!data || !acceptSeq(data.seq)) return;
    handlers.onBidPlaced?.(data);
  });

  source.addEventListener('AUCTION_SOLD', (raw) => {
    const data = safeJSON<AuctionSoldEvent>((raw as MessageEvent<string>).data);
    if (!data || !acceptSeq(data.seq)) return;
    handlers.onAuctionSold?.(data);
  });

  source.addEventListener('AUCTION_UNSOLD', (raw) => {
    const data = safeJSON<AuctionUnsoldEvent>((raw as MessageEvent<string>).data);
    if (!data || !acceptSeq(data.seq)) return;
    handlers.onAuctionUnsold?.(data);
  });

  source.addEventListener('resync', (raw) => {
    const data = safeJSON<{ reason?: string }>((raw as MessageEvent<string>).data);
    handlers.onResync?.(data?.reason ?? 'server_resync');
  });

  return () => {
    source.close();
  };
}

function safeJSON<T>(raw: string): T | null {
  try {
    return JSON.parse(raw) as T;
  } catch {
    return null;
  }
}
