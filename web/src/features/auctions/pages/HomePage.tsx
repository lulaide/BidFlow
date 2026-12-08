import { useCallback, useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Banner, Button, LayerCard, Tabs, Text } from '@cloudflare/kumo';
import { ArrowRightIcon, ClockIcon, FireIcon, PlusIcon, XIcon } from '@phosphor-icons/react';
import { ApiError } from '@/shared/api';
import type { AuctionSummary } from '@/shared/api';
import { formatPrice } from '@/shared/lib/format';
import { AuctionThumb, Countdown, StatusBadge, UserAvatar } from '@/shared/ui';
import { getHotAuctions, listAuctions } from '@/features/auctions';
import type { AuctionFilterStatus } from '@/features/auctions';

function calcGainPct(currentPrice: number, startPrice: number): string | null {
  if (currentPrice <= startPrice || startPrice <= 0) return null;
  const pct = ((currentPrice - startPrice) / startPrice) * 100;
  return `+${pct >= 100 ? pct.toFixed(0) : pct.toFixed(1)}%`;
}

export function HomePage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const searchQuery = searchParams.get('q') ?? '';

  const [status, setStatus] = useState<AuctionFilterStatus>('ALL');
  const [items, setItems] = useState<AuctionSummary[]>([]);
  const [total, setTotal] = useState(0);
  const [hotItems, setHotItems] = useState<AuctionSummary[]>([]);
  const [serverOffsetMs, setServerOffsetMs] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const loadList = useCallback(async () => {
    setError(null);
    try {
      const res = await listAuctions({ status, q: searchQuery, page: 1, pageSize: 24 });
      setItems(res.items);
      setTotal(res.total);
      setServerOffsetMs(Date.parse(res.server_now) - Date.now());
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '加载拍品列表失败');
    } finally {
      setLoading(false);
    }
  }, [status, searchQuery]);

  const loadHot = useCallback(async () => {
    try {
      const res = await getHotAuctions(5);
      setHotItems(res.items);
      setServerOffsetMs(Date.parse(res.server_now) - Date.now());
    } catch {
      // 热门榜单降级静默处理，不影响主列表。
    }
  }, []);

  useEffect(() => {
    setLoading(true);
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

  return (
    <div className="grid gap-6">
      {/* 顶部热门趋势条（紧凑 Ticker 卡片） */}
      {hotItems.length > 0 && (
        <section className="grid gap-3">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-1.5">
              <FireIcon size={16} weight="fill" className="text-kumo-brand" />
              <Text as="h2" variant="heading3">
                热门趋势
              </Text>
            </div>
            <span className="text-kumo-subtle text-xs">按出价活跃度实时排序</span>
          </div>

          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
            {hotItems.map((item, idx) => {
              const displayPrice = item.current_price > 0 ? item.current_price : item.start_price;
              const gain = calcGainPct(item.current_price, item.start_price);
              return (
                <Link
                  key={item.id}
                  to={`/auctions/${item.id}`}
                  className="bg-kumo-base ring-kumo-line hover:bg-kumo-tint flex flex-col justify-between gap-2.5 rounded-xl px-3.5 py-3 shadow-xs ring-1"
                >
                  <div className="flex items-start gap-2.5">
                    <AuctionThumb
                      id={item.id}
                      title={item.title}
                      coverUrl={item.cover_url}
                      size={36}
                    />
                    <div className="min-w-0 flex-1">
                      <div className="text-kumo-default line-clamp-2 text-sm leading-snug font-medium">
                        {item.title}
                      </div>
                    </div>
                  </div>

                  <div className="flex items-baseline justify-between gap-2 pt-0.5">
                    <div className="flex items-baseline gap-1.5">
                      <span className="text-kumo-default font-mono text-sm font-semibold tabular-nums">
                        {formatPrice(displayPrice)}
                      </span>
                      {gain && (
                        <span className="text-kumo-success font-mono text-xs font-medium tabular-nums">
                          {gain}
                        </span>
                      )}
                    </div>
                    <span className="text-kumo-subtle font-mono text-xs tabular-nums">
                      #{idx + 1} · {item.bid_count} 笔
                    </span>
                  </div>
                </Link>
              );
            })}
          </div>
        </section>
      )}

      {/* 市场筛选工具栏 */}
      <section className="grid gap-4">
        <div className="border-kumo-line flex flex-wrap items-center justify-between gap-3 border-b pb-3">
          <div className="flex flex-wrap items-center gap-3">
            <Tabs
              variant="segmented"
              value={status}
              onValueChange={(v) => setStatus(v as AuctionFilterStatus)}
              tabs={[
                { value: 'ALL', label: '全部市场' },
                { value: 'LIVE', label: '进行中' },
                { value: 'UPCOMING', label: '即将开拍' },
                { value: 'ENDED', label: '已结束' },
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

        {loading ? (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {[1, 2, 3, 4, 5, 6].map((k) => (
              <div key={k} className="skeleton ring-kumo-line h-44 rounded-xl ring-1" />
            ))}
          </div>
        ) : items.length === 0 ? (
          <LayerCard className="ring-kumo-line px-6 py-10 text-center shadow-xs ring-1">
            <div className="grid justify-items-center gap-3">
              <Text as="h3" variant="heading3">
                暂无匹配的拍品
              </Text>
              <Text variant="secondary">试试切换筛选条件，或者发布一件新拍品。</Text>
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
                  {/* 顶部：方形缩略图 + 标题 + 状态 */}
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

                  {/* 中部：价格 + 涨幅 + 倒计时 */}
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

                  {/* 底部：领先者 + 出价数 + 操作提示 */}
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
      </section>
    </div>
  );
}
