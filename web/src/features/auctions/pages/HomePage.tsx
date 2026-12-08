import { useCallback, useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { Link } from 'react-router';
import { Badge, Banner, Button, Input, LayerCard, Tabs, Text } from '@cloudflare/kumo';
import { FireIcon, MagnifyingGlassIcon, PlusIcon } from '@phosphor-icons/react';
import { ApiError } from '@/shared/api';
import type { AuctionSummary } from '@/shared/api';
import { formatCents } from '@/shared/lib/format';
import { Countdown, StatusBadge, UserAvatar } from '@/shared/ui';
import { getHotAuctions, listAuctions } from '@/features/auctions';
import type { AuctionFilterStatus } from '@/features/auctions';

export function HomePage() {
  const [status, setStatus] = useState<AuctionFilterStatus>('ALL');
  const [searchInput, setSearchInput] = useState('');
  const [searchQuery, setSearchQuery] = useState('');

  const [items, setItems] = useState<AuctionSummary[]>([]);
  const [total, setTotal] = useState(0);
  const [hotItems, setHotItems] = useState<AuctionSummary[]>([]);
  const [hotSource, setHotSource] = useState<string>('');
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
      setHotSource(res.source);
      setServerOffsetMs(Date.parse(res.server_now) - Date.now());
    } catch {
      // 热榜失败静默降级，不影响主大厅列表。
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

  const handleSearch = (e: FormEvent) => {
    e.preventDefault();
    setSearchQuery(searchInput);
  };

  return (
    <div className="grid gap-8">
      {/* 实时热门竞拍榜（Redis ZSET） */}
      <section className="grid gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <FireIcon size={18} weight="fill" className="text-kumo-brand" />
            <Text as="h2" variant="heading3">
              实时竞拍热榜
            </Text>
            <Badge variant="outline">
              {hotSource === 'redis_zset' ? 'Redis ZSET' : '实时出价热度'}
            </Badge>
          </div>
          <Text size="sm" variant="secondary">
            按在拍场次出价次数实时排行（每 5 秒自动刷新）
          </Text>
        </div>

        {hotItems.length > 0 ? (
          <div className="grid gap-3 md:grid-cols-5">
            {hotItems.map((item, idx) => (
              <Link
                key={item.id}
                to={`/auctions/${item.id}`}
                className="group bg-kumo-base ring-kumo-line hover:bg-kumo-tint block rounded-xl px-4 py-3.5 shadow-sm ring"
              >
                <div className="grid gap-2">
                  <div className="flex items-center justify-between gap-2">
                    <Badge variant={idx === 0 ? 'orange' : 'neutral'}>#{idx + 1}</Badge>
                    <span className="text-kumo-subtle font-mono text-xs">
                      {item.bid_count} 次出价
                    </span>
                  </div>
                  <div className="text-kumo-default line-clamp-1 text-sm font-medium">
                    {item.title}
                  </div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-kumo-brand font-mono text-sm font-semibold">
                      {formatCents(item.current_price > 0 ? item.current_price : item.start_price)}
                    </span>
                    <Countdown
                      targetIso={item.end_at}
                      serverOffsetMs={serverOffsetMs}
                      className="text-kumo-subtle text-xs"
                    />
                  </div>
                </div>
              </Link>
            ))}
          </div>
        ) : (
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            <Text variant="secondary">
              当前暂无进行中的热门竞拍，发布拍品或启动演示机器人即可看到实时热榜波动。
            </Text>
          </LayerCard>
        )}
      </section>

      {/* 大厅筛选与列表 */}
      <section className="grid gap-4">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="grid gap-1">
            <div className="flex items-center gap-2">
              <Text as="h1" variant="heading2">
                竞拍大厅
              </Text>
              <Badge variant="neutral">{total} 场</Badge>
            </div>
            <Text variant="secondary">支持实时出价、防狙击延时与多实例 SSE 秒级同步。</Text>
          </div>
          <Link to="/auctions/new">
            <Button variant="primary" icon={<PlusIcon size={16} />}>
              发布拍品
            </Button>
          </Link>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3">
          <Tabs
            variant="segmented"
            value={status}
            onValueChange={(v) => setStatus(v as AuctionFilterStatus)}
            tabs={[
              { value: 'ALL', label: '全部' },
              { value: 'LIVE', label: '竞拍中' },
              { value: 'UPCOMING', label: '即将开拍' },
              { value: 'ENDED', label: '已结束' },
            ]}
          />

          <form onSubmit={handleSearch} className="flex items-center gap-2">
            <Input
              size="sm"
              placeholder="搜索拍品标题…"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
            />
            <Button
              type="submit"
              size="sm"
              variant="secondary"
              icon={<MagnifyingGlassIcon size={14} />}
            >
              搜索
            </Button>
          </form>
        </div>

        {error && <Banner variant="error" title="加载失败" description={error} />}

        {loading ? (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {[1, 2, 3].map((k) => (
              <div key={k} className="skeleton ring-kumo-line h-72 rounded-xl ring" />
            ))}
          </div>
        ) : items.length === 0 ? (
          <LayerCard className="ring-kumo-line px-6 py-8 text-center shadow-sm ring">
            <div className="grid justify-items-center gap-3">
              <Text as="h3" variant="heading3">
                暂无符合条件的拍品
              </Text>
              <Text variant="secondary">换个筛选条件，或者发布你的第一件拍品吧。</Text>
              <Link to="/auctions/new">
                <Button variant="primary">去发布拍品</Button>
              </Link>
            </div>
          </LayerCard>
        ) : (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {items.map((item) => {
              const displayPrice = item.current_price > 0 ? item.current_price : item.start_price;
              const isUpcoming = item.display_status === 'UPCOMING';
              const isLive = item.display_status === 'LIVE';
              return (
                <Link
                  key={item.id}
                  to={`/auctions/${item.id}`}
                  className="bg-kumo-base ring-kumo-line hover:bg-kumo-tint flex flex-col overflow-hidden rounded-xl shadow-sm ring"
                >
                  <div className="bg-kumo-recessed relative h-44 w-full">
                    {item.cover_url ? (
                      <img
                        src={item.cover_url}
                        alt={item.title}
                        className="h-full w-full object-cover"
                      />
                    ) : (
                      <div className="from-kumo-recessed to-kumo-tint text-kumo-subtle flex h-full w-full items-center justify-center bg-gradient-to-br px-4 text-center text-sm">
                        {item.title}
                      </div>
                    )}
                    <div className="absolute top-3 left-3">
                      <StatusBadge status={item.display_status} />
                    </div>
                  </div>

                  <div className="flex flex-1 flex-col justify-between gap-4 px-5 py-4">
                    <div className="grid gap-1.5">
                      <div className="text-kumo-default line-clamp-1 text-base font-semibold">
                        {item.title}
                      </div>
                      <div className="text-kumo-subtle line-clamp-2 text-sm">
                        {item.description || '暂无拍品描述'}
                      </div>
                    </div>

                    <div className="border-kumo-line grid gap-3 border-t pt-3">
                      <div className="flex items-baseline justify-between gap-2">
                        <span className="text-kumo-subtle text-xs">
                          {item.current_price > 0 ? '当前最高价' : '起拍价'}
                        </span>
                        <span className="text-kumo-default font-mono text-lg font-semibold">
                          {formatCents(displayPrice)}
                        </span>
                      </div>

                      <div className="text-kumo-subtle flex items-center justify-between gap-2 text-xs">
                        <div className="flex items-center gap-1.5">
                          {item.leader ? (
                            <>
                              <UserAvatar
                                publicId={item.leader.public_id}
                                nickname={item.leader.nickname}
                                avatarUrl={item.leader.avatar_url}
                                size={18}
                              />
                              <span className="max-w-28 truncate">{item.leader.nickname}</span>
                            </>
                          ) : (
                            <span>暂无人出价</span>
                          )}
                          <span>· {item.bid_count} 笔</span>
                        </div>

                        {isUpcoming && (
                          <span className="text-kumo-info">
                            开拍{' '}
                            <Countdown
                              targetIso={item.starts_at}
                              serverOffsetMs={serverOffsetMs}
                              onReached={() => void loadList()}
                            />
                          </span>
                        )}
                        {isLive && (
                          <span className="text-kumo-default">
                            剩余{' '}
                            <Countdown targetIso={item.end_at} serverOffsetMs={serverOffsetMs} />
                          </span>
                        )}
                      </div>
                    </div>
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
