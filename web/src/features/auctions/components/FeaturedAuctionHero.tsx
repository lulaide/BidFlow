import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router';
import { Button } from '@cloudflare/kumo';
import { ArrowRightIcon, CaretLeftIcon, CaretRightIcon, ClockIcon } from '@phosphor-icons/react';
import { subscribeAuctionEvents } from '@/shared/api';
import type { AuctionDetailSnapshot, AuctionSummary, PriceCurvePoint } from '@/shared/api';
import { formatPrice } from '@/shared/lib/format';
import { AuctionThumb, Countdown, UserAvatar } from '@/shared/ui';
import { getAuctionDetail, getPriceCurve } from '@/features/auctions';
import { PriceStepChart } from '@/features/auctions/components/PriceStepChart';

interface FeaturedAuctionHeroProps {
  hotItems: AuctionSummary[];
  activeIndex: number;
  onSelectIndex: (nextIndex: number) => void;
  serverOffsetMs: number;
}

function formatGainPct(currentPrice: number, startPrice: number): string | null {
  if (currentPrice <= startPrice || startPrice <= 0) return null;
  const pct = ((currentPrice - startPrice) / startPrice) * 100;
  return `+${pct >= 100 ? pct.toFixed(0) : pct.toFixed(1)}%`;
}

// 首页焦点热拍卡片：默认展示当前最火的在拍场次，并实时订阅出价与走势图更新。
export function FeaturedAuctionHero({
  hotItems,
  activeIndex,
  onSelectIndex,
  serverOffsetMs,
}: FeaturedAuctionHeroProps) {
  const safeIndex = hotItems.length > 0 ? activeIndex % hotItems.length : 0;
  const currentSummary = hotItems[safeIndex];
  const auctionId = currentSummary?.id ?? '';

  const [snapshot, setSnapshot] = useState<AuctionDetailSnapshot | null>(null);
  const [curve, setCurve] = useState<PriceCurvePoint[]>([]);
  const [localOffsetMs, setLocalOffsetMs] = useState(serverOffsetMs);

  useEffect(() => {
    setLocalOffsetMs(serverOffsetMs);
  }, [serverOffsetMs]);

  const loadFeatured = useCallback(async (id: string) => {
    if (!id) return;
    try {
      const snap = await getAuctionDetail(id);
      const pts = await getPriceCurve(id, snap.auction.version);
      setSnapshot(snap);
      setCurve(pts);
      setLocalOffsetMs(Date.parse(snap.server_now) - Date.now());
    } catch {
      // 焦点加载失败时降级展示摘要数据，不阻断首页。
    }
  }, []);

  useEffect(() => {
    if (!auctionId) return;
    void loadFeatured(auctionId);
  }, [auctionId, loadFeatured]);

  const snapId = snapshot?.auction.id;
  const snapVersion = snapshot?.auction.version;
  useEffect(() => {
    if (!snapId || snapId !== auctionId || snapVersion === undefined) {
      return;
    }

    return subscribeAuctionEvents(snapId, {
      afterSeq: snapVersion,
      onBidPlaced: (ev) => {
        setSnapshot((prev) => {
          if (!prev || prev.auction.id !== snapId || ev.version <= prev.auction.version) {
            return prev;
          }
          return {
            ...prev,
            auction: {
              ...prev.auction,
              current_price: ev.current_price,
              next_min_bid: ev.next_min_bid,
              bid_count: ev.bid_count,
              version: ev.version,
              end_at: ev.end_at,
              leader: {
                public_id: ev.bid.bidder_public_id,
                nickname: ev.bid.bidder_nickname,
                avatar_url:
                  prev.auction.leader?.public_id === ev.bid.bidder_public_id
                    ? prev.auction.leader.avatar_url
                    : null,
              },
            },
          };
        });

        setCurve((prev) => {
          if (prev.some((p) => p.bid_seq === ev.bid.bid_seq)) return prev;
          return [
            ...prev,
            {
              bid_seq: ev.bid.bid_seq,
              amount: ev.bid.amount,
              bidder_public_id: ev.bid.bidder_public_id,
              bidder_nickname: ev.bid.bidder_nickname,
              created_at: ev.bid.created_at,
            },
          ];
        });
      },
      onAuctionSold: (ev) => {
        setSnapshot((prev) =>
          prev && prev.auction.id === snapId
            ? {
                ...prev,
                auction: {
                  ...prev.auction,
                  status: 'SOLD',
                  display_status: 'SOLD',
                  current_price: ev.final_price,
                  version: ev.version,
                },
              }
            : prev,
        );
      },
      onAuctionUnsold: (ev) => {
        setSnapshot((prev) =>
          prev && prev.auction.id === snapId
            ? {
                ...prev,
                auction: {
                  ...prev.auction,
                  status: 'UNSOLD',
                  display_status: 'UNSOLD',
                  version: ev.version,
                },
              }
            : prev,
        );
      },
      onResync: () => {
        void loadFeatured(snapId);
      },
    });
  }, [auctionId, snapId, snapVersion, loadFeatured]);

  if (!currentSummary) {
    return null;
  }

  const activeAuction =
    snapshot && snapshot.auction.id === currentSummary.id ? snapshot.auction : currentSummary;
  const displayPrice =
    activeAuction.current_price > 0 ? activeAuction.current_price : activeAuction.start_price;
  const gain = formatGainPct(activeAuction.current_price, activeAuction.start_price);

  const prevIdx = (safeIndex - 1 + hotItems.length) % hotItems.length;
  const nextIdx = (safeIndex + 1) % hotItems.length;
  const prevItem = hotItems[prevIdx];
  const nextItem = hotItems[nextIdx];

  return (
    <div className="bg-kumo-base ring-kumo-line flex h-full flex-col justify-between rounded-xl p-5 shadow-xs ring-1">
      <div className="grid items-center gap-5 md:grid-cols-12">
        {/* 左侧信息与快捷入口 */}
        <div className="grid gap-4 md:col-span-5">
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="text-kumo-success inline-flex items-center gap-1.5 font-medium">
              <span className="bg-kumo-success h-2 w-2 rounded-full" />
              焦点热拍
            </span>
            <span className="text-kumo-subtle inline-flex items-center gap-1">
              <ClockIcon size={13} />
              <Countdown
                targetIso={activeAuction.end_at}
                serverOffsetMs={localOffsetMs}
                className="text-kumo-default font-medium"
              />
            </span>
          </div>

          <div className="flex items-start gap-3">
            <AuctionThumb
              id={activeAuction.id}
              title={activeAuction.title}
              coverUrl={activeAuction.cover_url}
              size={46}
            />
            <div className="min-w-0 flex-1">
              <Link
                to={`/auctions/${activeAuction.id}`}
                className="text-kumo-default hover:text-kumo-link line-clamp-2 text-lg leading-snug font-semibold"
              >
                {activeAuction.title}
              </Link>
              <p className="text-kumo-subtle mt-1 line-clamp-1 text-xs">
                {activeAuction.description || `起拍 ${formatPrice(activeAuction.start_price)}`}
              </p>
            </div>
          </div>

          <div className="grid gap-1">
            <span className="text-kumo-subtle text-xs">
              {activeAuction.current_price > 0 ? '当前最高价' : '起拍价'}
            </span>
            <div className="flex items-baseline gap-2">
              <span className="text-kumo-default font-mono text-3xl font-semibold tabular-nums">
                {formatPrice(displayPrice)}
              </span>
              {gain && (
                <span className="bg-kumo-recessed text-kumo-success rounded px-1.5 py-0.5 font-mono text-xs font-medium tabular-nums">
                  {gain}
                </span>
              )}
            </div>
          </div>

          <div className="bg-kumo-recessed flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs">
            <div className="flex min-w-0 items-center gap-2">
              {activeAuction.leader ? (
                <>
                  <UserAvatar
                    publicId={activeAuction.leader.public_id}
                    nickname={activeAuction.leader.nickname}
                    avatarUrl={activeAuction.leader.avatar_url}
                    size={20}
                  />
                  <span className="text-kumo-default truncate font-medium">
                    {activeAuction.leader.nickname}
                  </span>
                  <span className="text-kumo-subtle shrink-0">领先</span>
                </>
              ) : (
                <span className="text-kumo-subtle">等待首位出价</span>
              )}
            </div>
            <span className="text-kumo-subtle shrink-0 font-mono tabular-nums">
              {activeAuction.bid_count} 笔出价
            </span>
          </div>

          <div className="flex items-center gap-3">
            <Link to={`/auctions/${activeAuction.id}`} className="flex-1">
              <Button variant="primary" className="w-full" icon={<ArrowRightIcon size={15} />}>
                立即参与出价
              </Button>
            </Link>
          </div>
        </div>

        {/* 右侧实时阶梯价格走势图 */}
        <div className="md:col-span-7">
          <div className="mb-1 flex items-center justify-between px-1 text-xs">
            <span className="text-kumo-subtle">实时出价走势</span>
            <span className="text-kumo-subtle font-mono tabular-nums">
              起拍 {formatPrice(activeAuction.start_price)} · 加价{' '}
              {formatPrice(activeAuction.min_increment)}
            </span>
          </div>
          <PriceStepChart
            startPrice={activeAuction.start_price}
            startsAt={activeAuction.starts_at}
            points={snapshot && snapshot.auction.id === activeAuction.id ? curve : []}
            height={235}
          />
        </div>
      </div>

      {/* 底部多场热拍切换栏（Polymarket 轮播条风格） */}
      {hotItems.length > 1 && (
        <div className="border-kumo-line mt-4 flex items-center justify-between gap-3 border-t pt-3 text-xs">
          <button
            type="button"
            onClick={() => onSelectIndex(prevIdx)}
            className="text-kumo-subtle hover:text-kumo-default flex max-w-44 cursor-pointer items-center gap-1 truncate"
          >
            <CaretLeftIcon size={14} className="shrink-0" />
            <span className="truncate">{prevItem.title}</span>
          </button>

          <div className="flex items-center gap-1.5" role="tablist" aria-label="切换焦点热拍">
            {hotItems.map((item, idx) => (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={idx === safeIndex}
                aria-label={item.title}
                onClick={() => onSelectIndex(idx)}
                className={`h-1.5 cursor-pointer rounded-full ${
                  idx === safeIndex
                    ? 'bg-kumo-default w-5'
                    : 'bg-kumo-line hover:bg-kumo-subtle w-1.5'
                }`}
              />
            ))}
          </div>

          <button
            type="button"
            onClick={() => onSelectIndex(nextIdx)}
            className="text-kumo-subtle hover:text-kumo-default flex max-w-44 cursor-pointer items-center justify-end gap-1 truncate"
          >
            <span className="truncate">{nextItem.title}</span>
            <CaretRightIcon size={14} className="shrink-0" />
          </button>
        </div>
      )}
    </div>
  );
}
