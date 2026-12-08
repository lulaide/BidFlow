import { useCallback, useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Banner, Button, LayerCard, Tabs, Text } from '@cloudflare/kumo';
import {
  ArrowRightIcon,
  CaretRightIcon,
  ClockIcon,
  FireIcon,
  PlusIcon,
  XIcon,
} from '@phosphor-icons/react';
import { ApiError } from '@/shared/api';
import type { AuctionSummary } from '@/shared/api';
import { formatPrice } from '@/shared/lib/format';
import { AuctionThumb, Countdown, StatusBadge, UserAvatar } from '@/shared/ui';
import { getHotAuctions, listAuctions } from '@/features/auctions';
import type { AuctionFilterStatus } from '@/features/auctions';
import { FeaturedAuctionHero } from '@/features/auctions/components/FeaturedAuctionHero';

function calcGainPct(currentPrice: number, startPrice: number): string | null {
  if (currentPrice <= startPrice || startPrice <= 0) return null;
  const pct = ((currentPrice - startPrice) / startPrice) * 100;
  return `+${pct >= 100 ? pct.toFixed(0) : pct.toFixed(1)}%`;
}

export function HomePage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const searchQuery = searchParams.get('q') ?? '';

  // 默认只展示进行中的拍品，避免已结拍场次占满首页。
  const [status, setStatus] = useState<AuctionFilterStatus>('LIVE');
  const [items, setItems] = useState<AuctionSummary[]>([]);
  const [total, setTotal] = useState(0);
  const [hotItems, setHotItems] = useState<AuctionSummary[]>([]);
  const [featuredId, setFeaturedId] = useState<string | null>(null);
  const [serverOffsetMs, setServerOffsetMs] = useState(0);
  const [initialLoading, setInitialLoading] = useState(true);
  const [fetching, setFetching] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const loadList = useCallback(async () => {
    setError(null);
    setFetching(true);
    try {
      const res = await listAuctions({ status, q: searchQuery, page: 1, pageSize: 24 });
      setItems(res.items);
      setTotal(res.total);
      setServerOffsetMs(Date.parse(res.server_now) - Date.now());
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '加载拍品列表失败');
    } finally {
      setInitialLoading(false);
      setFetching(false);
    }
  }, [status, searchQuery]);

  const loadHot = useCallback(async () => {
    try {
      const res = await getHotAuctions(5);
      setHotItems(res.items);
      setServerOffsetMs(Date.parse(res.server_now) - Date.now());
    } catch {
      // 热门榜单静默降级，不影响主列表。
    }
  }, []);

  useEffect(() => {
    void loadList();
  }, [loadList]);

  useEffect(() => {
    void loadHot();
    const timer = window.setInterval(() => {
      void loadHot();
    }, 5000);
    return () => window.clearInterval(timer);
  }, [loadHot]);

  const clearSearch = () => {
    const next = new URLSearchParams(searchParams);
    next.delete('q');
    setSearchParams(next);
  };

  const resolvedFeaturedIdx = featuredId
    ? Math.max(
        0,
        hotItems.findIndex((it) => it.id === featuredId),
      )
    : 0;
  const safeFeaturedIdx = hotItems.length > 0 ? resolvedFeaturedIdx % hotItems.length : 0;

  const handleSelectFeaturedIndex = (nextIdx: number) => {
    const target = hotItems[nextIdx];
    if (target) {
      setFeaturedId(target.id);
    }
  };

  return (
    <div className="grid gap-7">
      {/* 顶部 Polymarket 双栏首屏：左 8 栏焦点热拍（实时走势图）+ 右 4 栏热门榜单 */}
      {!searchQuery && hotItems.length > 0 && (
        <section className="grid items-stretch gap-5 lg:grid-cols-12">
          <div className="lg:col-span-8">
            <FeaturedAuctionHero
              hotItems={hotItems}
              activeIndex={safeFeaturedIdx}
              onSelectIndex={handleSelectFeaturedIndex}
              serverOffsetMs={serverOffsetMs}
            />
          </div>

          <aside className="lg:col-span-4">
            <div className="bg-kumo-base ring-kumo-line flex h-full flex-col justify-between rounded-xl p-5 shadow-xs ring-1">
              <div>
                <div className="mb-3 flex items-center justify-between">
                  <div className="flex items-center gap-1.5">
                    <FireIcon size={16} weight="fill" className="text-kumo-brand" />
                    <Text as="h2" variant="heading3">
                      热门榜单
                    </Text>
                  </div>
                  <span className="text-kumo-subtle text-xs">出价热度</span>
                </div>

                <div className="divide-kumo-line divide-y">
                  {hotItems.map((item, idx) => {
                    const displayPrice =
                      item.current_price > 0 ? item.current_price : item.start_price;
                    const isFeatured = idx === safeFeaturedIdx;
                    return (
                      <Link
                        key={item.id}
                        to={`/auctions/${item.id}`}
                        className={`hover:bg-kumo-tint -mx-2 flex items-center justify-between gap-3 rounded-lg px-2 py-2.5 ${
                          isFeatured ? 'bg-kumo-recessed' : ''
                        }`}
                      >
                        <div className="flex min-w-0 items-center gap-2.5">
                          <span
                            className={`w-4 shrink-0 text-center font-mono text-xs font-semibold tabular-nums ${
                              idx === 0 ? 'text-kumo-brand' : 'text-kumo-subtle'
                            }`}
                          >
                            {idx + 1}
                          </span>
                          <AuctionThumb
                            id={item.id}
                            title={item.title}
                            coverUrl={item.cover_url}
                            size={28}
                          />
                          <span className="text-kumo-default truncate text-sm font-medium">
                            {item.title}
                          </span>
                        </div>

                        <div className="flex shrink-0 items-center gap-2">
                          <div className="text-right">
                            <div className="text-kumo-default font-mono text-xs font-semibold tabular-nums">
                              {formatPrice(displayPrice)}
                            </div>
                            <div className="text-kumo-subtle font-mono text-[11px] tabular-nums">
                              {item.bid_count} 笔
                            </div>
                          </div>
                          <CaretRightIcon size={13} className="text-kumo-subtle" />
                        </div>
                      </Link>
                    );
                  })}
                </div>
              </div>

              <div className="border-kumo-line mt-4 border-t pt-3">
                <Link to="/auctions/new">
                  <Button variant="secondary" className="w-full" icon={<PlusIcon size={15} />}>
                    发布我的拍品
                  </Button>
                </Link>
              </div>
            </div>
          </aside>
        </section>
      )}

      {/* 下半区：拍品市场列表（默认进行中，切换标签保持布局高度稳定零抖动） */}
      <section className="grid gap-4">
        <div className="border-kumo-line flex flex-wrap items-center justify-between gap-3 border-b pb-3">
          <div className="flex flex-wrap items-center gap-3">
            <Tabs
              variant="segmented"
              value={status}
              onValueChange={(v) => setStatus(v as AuctionFilterStatus)}
              tabs={[
                { value: 'LIVE', label: '进行中' },
                { value: 'UPCOMING', label: '即将开拍' },
                { value: 'ENDED', label: '已结束' },
                { value: 'ALL', label: '全部市场' },
              ]}
            />
            <span className="text-kumo-subtle text-sm tabular-nums">共 {total} 场</span>
            {searchQuery && (
              <button
                type="button"
                onClick={clearSearch}
                className="bg-kumo-tint text-kumo-default ring-kumo-line hover:bg-kumo-recessed inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-1 text-xs font-medium ring-1"
              >
                <span>搜索：{searchQuery}</span>
                <XIcon size={12} />
              </button>
            )}
          </div>

          <Link to="/auctions/new">
            <Button size="sm" variant="primary" icon={<PlusIcon size={15} />}>
              发布拍品
            </Button>
          </Link>
        </div>

        {error && <Banner variant="error" title="加载失败" description={error} />}

        <div className={`min-h-80 ${fetching && !initialLoading ? 'opacity-65' : ''}`}>
          {initialLoading ? (
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {[1, 2, 3, 4, 5, 6].map((k) => (
                <div key={k} className="skeleton ring-kumo-line h-44 rounded-xl ring-1" />
              ))}
            </div>
          ) : items.length === 0 ? (
            <LayerCard className="ring-kumo-line px-6 py-12 text-center shadow-xs ring-1">
              <div className="grid justify-items-center gap-3">
                <Text as="h3" variant="heading3">
                  {status === 'UPCOMING'
                    ? '暂无即将开拍的场次'
                    : status === 'LIVE'
                      ? '当前暂无进行中的拍品'
                      : '暂无匹配的拍品'}
                </Text>
                <Text variant="secondary">可以切换其他分类查看，或者发布一件新拍品。</Text>
                <Link to="/auctions/new">
                  <Button variant="primary">发布拍品</Button>
                </Link>
              </div>
            </LayerCard>
          ) : (
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {items.map((item) => {
                const displayPrice = item.current_price > 0 ? item.current_price : item.start_price;
                const gain = calcGainPct(item.current_price, item.start_price);
                const isUpcoming = item.display_status === 'UPCOMING';
                const isLive = item.display_status === 'LIVE';

                return (
                  <Link
                    key={item.id}
                    to={`/auctions/${item.id}`}
                    className="group bg-kumo-base ring-kumo-line hover:bg-kumo-tint flex flex-col justify-between rounded-xl p-4 shadow-xs ring-1"
                  >
                    <div className="flex items-start gap-3">
                      <AuctionThumb
                        id={item.id}
                        title={item.title}
                        coverUrl={item.cover_url}
                        size={46}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-start justify-between gap-2">
                          <h3 className="text-kumo-default line-clamp-2 text-[15px] leading-snug font-semibold">
                            {item.title}
                          </h3>
                          {isLive ? (
                            <span
                              className="bg-kumo-success mt-1.5 h-2 w-2 shrink-0 rounded-full"
                              title="进行中"
                            />
                          ) : (
                            <div className="shrink-0">
                              <StatusBadge status={item.display_status} />
                            </div>
                          )}
                        </div>
                        <p className="text-kumo-subtle mt-1 line-clamp-1 text-xs">
                          {item.description || `起拍 ${formatPrice(item.start_price)}`}
                        </p>
                      </div>
                    </div>

                    <div className="mt-4 flex items-end justify-between gap-3">
                      <div className="grid gap-0.5">
                        <span className="text-kumo-subtle text-xs">
                          {item.current_price > 0 ? '当前最高价' : '起拍价'}
                        </span>
                        <div className="flex items-baseline gap-2">
                          <span className="text-kumo-default font-mono text-xl font-semibold tabular-nums">
                            {formatPrice(displayPrice)}
                          </span>
                          {gain && (
                            <span className="bg-kumo-recessed text-kumo-success rounded px-1.5 py-0.5 font-mono text-xs font-medium tabular-nums">
                              {gain}
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="text-right">
                        {isUpcoming ? (
                          <div className="text-kumo-info flex items-center gap-1 text-xs">
                            <ClockIcon size={13} />
                            <Countdown
                              targetIso={item.starts_at}
                              serverOffsetMs={serverOffsetMs}
                              onReached={() => void loadList()}
                            />
                          </div>
                        ) : isLive ? (
                          <div className="text-kumo-subtle flex items-center gap-1 text-xs">
                            <ClockIcon size={13} />
                            <Countdown
                              targetIso={item.end_at}
                              serverOffsetMs={serverOffsetMs}
                              className="text-kumo-default font-medium"
                            />
                          </div>
                        ) : (
                          <span className="text-kumo-subtle text-xs">
                            {item.status === 'SOLD' ? '已结拍成交' : '已结束'}
                          </span>
                        )}
                      </div>
                    </div>

                    <div className="border-kumo-line mt-3.5 flex items-center justify-between gap-2 border-t pt-3 text-xs">
                      <div className="text-kumo-subtle flex min-w-0 items-center gap-1.5">
                        {item.leader ? (
                          <>
                            <UserAvatar
                              publicId={item.leader.public_id}
                              nickname={item.leader.nickname}
                              avatarUrl={item.leader.avatar_url}
                              size={18}
                            />
                            <span className="text-kumo-default max-w-24 truncate font-medium">
                              {item.leader.nickname}
                            </span>
                          </>
                        ) : (
                          <span>暂无人出价</span>
                        )}
                        <span>·</span>
                        <span className="tabular-nums">{item.bid_count} 笔</span>
                      </div>

                      <span className="text-kumo-link inline-flex shrink-0 items-center gap-1 font-medium">
                        {isLive ? '参与出价' : '查看详情'}
                        <ArrowRightIcon size={12} />
                      </span>
                    </div>
                  </Link>
                );
              })}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
