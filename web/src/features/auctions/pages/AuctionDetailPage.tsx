import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { Link, useParams } from 'react-router';
import { Badge, Banner, Button, Input, LayerCard, Text } from '@cloudflare/kumo';
import { ArrowLeftIcon, LightningIcon } from '@phosphor-icons/react';
import { ApiError, subscribeAuctionEvents } from '@/shared/api';
import type {
  AuctionDetailSnapshot,
  BidItem,
  PriceCurvePoint,
  SSEConnectionStatus,
} from '@/shared/api';
import { formatCents, formatLocalDateTime, parseYuanToCents } from '@/shared/lib/format';
import { Countdown, StatusBadge, UserAvatar } from '@/shared/ui';
import { useAuth } from '@/features/auth';
import { getAuctionDetail, getPriceCurve, placeBid } from '@/features/auctions';
import { PriceStepChart } from '@/features/auctions/components/PriceStepChart';

export function AuctionDetailPage() {
  const { id = '' } = useParams();
  const { user, refreshUser } = useAuth();

  const [snapshot, setSnapshot] = useState<AuctionDetailSnapshot | null>(null);
  const [curve, setCurve] = useState<PriceCurvePoint[]>([]);
  const [serverOffsetMs, setServerOffsetMs] = useState(0);
  const [sseStatus, setSseStatus] = useState<SSEConnectionStatus>('connecting');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [bidAmountYuan, setBidAmountYuan] = useState('');
  const [bidSubmitting, setBidSubmitting] = useState(false);
  const [bidFeedback, setBidFeedback] = useState<{
    variant: 'default' | 'alert' | 'error';
    title: string;
    description: string;
  } | null>(null);
  const [snipeFlash, setSnipeFlash] = useState(false);

  // 为同一出价意图保持稳定的幂等 request_id，弱网重试不会重复扣款。
  const requestIdRef = useRef<string>(crypto.randomUUID());

  const loadSnapshotAndCurve = useCallback(async () => {
    if (!id) return;
    setError(null);
    try {
      const snap = await getAuctionDetail(id);
      const points = await getPriceCurve(id, snap.auction.version);
      setSnapshot(snap);
      setCurve(points);
      setServerOffsetMs(Date.parse(snap.server_now) - Date.now());
      setBidAmountYuan((snap.auction.next_min_bid / 100).toFixed(2));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '加载拍品详情失败');
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    setLoading(true);
    void loadSnapshotAndCurve();
  }, [loadSnapshotAndCurve]);

  // 订阅该场次的实时 SSE 事件流（按 seq 去重，断线或收到 resync 时自动重读首屏对齐）。
  const initialVersion = snapshot?.auction.version;
  const auctionID = snapshot?.auction.id;
  useEffect(() => {
    if (!auctionID || initialVersion === undefined) {
      return;
    }

    const unsubscribe = subscribeAuctionEvents(auctionID, {
      afterSeq: initialVersion,
      onStatusChange: setSseStatus,
      onBidPlaced: (ev) => {
        setSnapshot((prev) => {
          if (!prev || ev.version <= prev.auction.version) return prev;
          const exists = prev.recent_bids.some((b) => b.bid_seq === ev.bid.bid_seq);
          const nextBids: BidItem[] = exists
            ? prev.recent_bids
            : [ev.bid, ...prev.recent_bids].slice(0, 50);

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
            recent_bids: nextBids,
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

        setBidAmountYuan((ev.next_min_bid / 100).toFixed(2));
        requestIdRef.current = crypto.randomUUID();

        if (ev.extended) {
          setSnipeFlash(true);
          window.setTimeout(() => setSnipeFlash(false), 4000);
        }

        // 同步刷新当前用户钱包（例如本人出价冻结或被反超资金实时解冻）。
        void refreshUser();
      },
      onAuctionSold: (ev) => {
        setSnapshot((prev) => {
          if (!prev || ev.version <= prev.auction.version) return prev;
          return {
            ...prev,
            auction: {
              ...prev.auction,
              status: 'SOLD',
              display_status: 'SOLD',
              current_price: ev.final_price,
              version: ev.version,
              leader: {
                public_id: ev.winner_public_id,
                nickname: ev.winner_nickname,
                avatar_url: prev.auction.leader?.avatar_url ?? null,
              },
            },
          };
        });
        void refreshUser();
      },
      onAuctionUnsold: (ev) => {
        setSnapshot((prev) => {
          if (!prev || ev.version <= prev.auction.version) return prev;
          return {
            ...prev,
            auction: {
              ...prev.auction,
              status: 'UNSOLD',
              display_status: 'UNSOLD',
              version: ev.version,
            },
          };
        });
        void refreshUser();
      },
      onResync: () => {
        void loadSnapshotAndCurve();
      },
    });

    return unsubscribe;
  }, [auctionID, initialVersion, loadSnapshotAndCurve, refreshUser]);

  const submitBidAmount = async (amountFen: number) => {
    if (!snapshot) return;
    setBidFeedback(null);
    setBidSubmitting(true);
    try {
      const res = await placeBid(snapshot.auction.id, {
        amount: amountFen,
        request_id: requestIdRef.current,
      });
      requestIdRef.current = crypto.randomUUID();
      setBidFeedback({
        variant: 'default',
        title: res.idempotent ? '已确认原出价（幂等命中）' : '出价成功！你当前处于领先',
        description: res.extended
          ? `已出价 ${formatCents(res.bid.amount)}，同时触发防狙击顺延 +30 秒。`
          : `已出价 ${formatCents(res.bid.amount)}，对应资金已冻结。`,
      });
      await refreshUser();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code !== 'SERVICE_UNAVAILABLE') {
          requestIdRef.current = crypto.randomUUID();
        }
        setBidFeedback({
          variant: 'error',
          title: '出价未成功',
          description: err.message,
        });
      } else {
        setBidFeedback({
          variant: 'error',
          title: '网络异常',
          description: '请重试（相同幂等键不会重复扣款）。',
        });
      }
    } finally {
      setBidSubmitting(false);
    }
  };

  const handleFormSubmit = (e: FormEvent) => {
    e.preventDefault();
    const cents = parseYuanToCents(bidAmountYuan);
    if (!cents) {
      setBidFeedback({
        variant: 'error',
        title: '金额无效',
        description: '请输入合法的人民币金额（最多两位小数）。',
      });
      return;
    }
    void submitBidAmount(cents);
  };

  if (loading) {
    return <Text variant="secondary">加载拍品实时快照中…</Text>;
  }

  if (error || !snapshot) {
    return (
      <div className="grid gap-4">
        <Banner variant="error" title="无法打开拍品" description={error ?? '拍品不存在'} />
        <Link to="/">
          <Button variant="secondary" icon={<ArrowLeftIcon size={14} />}>
            返回拍品大厅
          </Button>
        </Link>
      </div>
    );
  }

  const { auction, recent_bids: recentBids } = snapshot;
  const isSeller = Boolean(user && user.public_id === auction.seller.public_id);
  const isLeading = Boolean(user && auction.leader?.public_id === user.public_id);
  const isLive = auction.display_status === 'LIVE';
  const isUpcoming = auction.display_status === 'UPCOMING';
  const currentDisplayPrice =
    auction.current_price > 0 ? auction.current_price : auction.start_price;

  return (
    <div className="grid gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Link
          to="/"
          className="text-kumo-subtle hover:text-kumo-default inline-flex items-center gap-1.5 text-sm"
        >
          <ArrowLeftIcon size={14} />
          返回拍品大厅
        </Link>
        <div className="flex items-center gap-2">
          <Badge variant={sseStatus === 'live' ? 'success' : 'warning'} appearance="dot">
            {sseStatus === 'live'
              ? 'SSE 实时同步中'
              : sseStatus === 'connecting'
                ? '正在连接实时流'
                : '断线重连中'}
          </Badge>
          <Badge variant="outline">v{auction.version}</Badge>
        </div>
      </div>

      {snipeFlash && (
        <Banner
          variant="alert"
          icon={<LightningIcon size={16} />}
          title="触发防狙击延时 +30 秒"
          description="临近结拍产生新出价，结拍时间已自动顺延并同步至所有在线买家。"
        />
      )}

      {/* 顶部主信息 + 出价操作面板 */}
      <div className="grid gap-6 lg:grid-cols-12">
        <div className="grid gap-4 lg:col-span-7">
          <div className="bg-kumo-base ring-kumo-line overflow-hidden rounded-xl shadow-sm ring">
            <div className="bg-kumo-recessed h-72 w-full">
              {auction.cover_url ? (
                <img
                  src={auction.cover_url}
                  alt={auction.title}
                  className="h-full w-full object-cover"
                />
              ) : (
                <div className="from-kumo-recessed to-kumo-tint text-kumo-subtle flex h-full w-full items-center justify-center bg-gradient-to-br px-6 text-center text-base">
                  {auction.title}
                </div>
              )}
            </div>
            <div className="grid gap-3 px-5 py-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Text as="h1" variant="heading2">
                  {auction.title}
                </Text>
                <StatusBadge status={auction.display_status} />
              </div>
              <Text variant="secondary">{auction.description || '暂无详细描述'}</Text>
              <div className="border-kumo-line text-kumo-subtle flex flex-wrap items-center gap-4 border-t pt-3 text-xs">
                <div className="flex items-center gap-1.5">
                  <UserAvatar
                    publicId={auction.seller.public_id}
                    nickname={auction.seller.nickname}
                    avatarUrl={auction.seller.avatar_url}
                    size={20}
                  />
                  <span>卖家：{auction.seller.nickname}</span>
                </div>
                <span>起拍价：{formatCents(auction.start_price)}</span>
                <span>最小加价：{formatCents(auction.min_increment)}</span>
                <span>开拍：{formatLocalDateTime(auction.starts_at)}</span>
              </div>
            </div>
          </div>
        </div>

        <div className="grid content-start gap-4 lg:col-span-5">
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            <div className="grid gap-5">
              <div className="flex items-start justify-between gap-4">
                <div className="grid gap-1">
                  <Text size="sm" variant="secondary">
                    {auction.current_price > 0 ? '当前最高出价' : '起拍价（暂无人出价）'}
                  </Text>
                  <div className="text-kumo-brand font-mono text-3xl font-semibold">
                    {formatCents(currentDisplayPrice)}
                  </div>
                </div>
                <div className="text-right">
                  <Text size="sm" variant="secondary">
                    {isUpcoming ? '距离开拍' : isLive ? '距离结拍' : '当前状态'}
                  </Text>
                  <div className="text-kumo-default mt-1 text-lg font-semibold">
                    {isUpcoming ? (
                      <Countdown
                        targetIso={auction.starts_at}
                        serverOffsetMs={serverOffsetMs}
                        onReached={() => {
                          setSnapshot((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  auction: { ...prev.auction, display_status: 'LIVE' },
                                }
                              : prev,
                          );
                        }}
                      />
                    ) : isLive ? (
                      <Countdown
                        targetIso={auction.end_at}
                        serverOffsetMs={serverOffsetMs}
                        onReached={() => {
                          setSnapshot((prev) =>
                            prev && prev.auction.status === 'OPEN'
                              ? {
                                  ...prev,
                                  auction: { ...prev.auction, display_status: 'SETTLING' },
                                }
                              : prev,
                          );
                        }}
                      />
                    ) : (
                      <StatusBadge status={auction.display_status} />
                    )}
                  </div>
                </div>
              </div>

              <div className="bg-kumo-recessed flex items-center justify-between rounded-lg px-3.5 py-2.5 text-sm">
                <div className="flex items-center gap-2">
                  {auction.leader ? (
                    <>
                      <UserAvatar
                        publicId={auction.leader.public_id}
                        nickname={auction.leader.nickname}
                        avatarUrl={auction.leader.avatar_url}
                        size={24}
                      />
                      <span className="text-kumo-default font-medium">
                        {auction.leader.nickname}
                      </span>
                      {isLeading && <Badge variant="success">你正领先</Badge>}
                    </>
                  ) : (
                    <span className="text-kumo-subtle">等待首位出价者</span>
                  )}
                </div>
                <span className="text-kumo-subtle font-mono text-xs">
                  共 {auction.bid_count} 笔出价
                </span>
              </div>

              {auction.status === 'SOLD' && (
                <Banner
                  variant="default"
                  title={isLeading ? '恭喜你成功拍下本品！' : '本场拍卖已结拍成交'}
                  description={`最终成交价 ${formatCents(auction.current_price)}，中标者 ${auction.leader?.nickname ?? ''}。`}
                />
              )}

              {auction.status === 'UNSOLD' && (
                <Banner
                  variant="secondary"
                  title="本场拍卖已流拍"
                  description="结拍前无人出价，拍品已自动流拍。"
                />
              )}

              {bidFeedback && (
                <Banner
                  variant={bidFeedback.variant}
                  title={bidFeedback.title}
                  description={bidFeedback.description}
                />
              )}

              {isLive && (
                <div className="grid gap-3">
                  {!user ? (
                    <div className="grid gap-2">
                      <Text variant="secondary">登录后即可使用站内虚拟余额实时出价。</Text>
                      <Link to="/login">
                        <Button variant="primary" className="w-full">
                          登录后参与竞拍
                        </Button>
                      </Link>
                    </div>
                  ) : isSeller ? (
                    <Banner
                      variant="secondary"
                      title="你是本场卖家"
                      description="系统禁止卖家竞拍自己发布的拍品。"
                    />
                  ) : (
                    <form onSubmit={handleFormSubmit} className="grid gap-3">
                      <div className="text-kumo-subtle flex flex-wrap items-center justify-between gap-2 text-xs">
                        <span>最低下一口价：{formatCents(auction.next_min_bid)}</span>
                        <span>你的可用余额：{formatCents(user.available_balance)}</span>
                      </div>

                      <div className="grid grid-cols-3 gap-2">
                        {[1, 2, 5].map((mult) => {
                          const target =
                            auction.bid_count === 0
                              ? auction.start_price + (mult - 1) * auction.min_increment
                              : auction.current_price + mult * auction.min_increment;
                          return (
                            <Button
                              key={mult}
                              type="button"
                              size="sm"
                              variant="secondary"
                              disabled={bidSubmitting}
                              onClick={() => {
                                requestIdRef.current = crypto.randomUUID();
                                void submitBidAmount(target);
                              }}
                            >
                              {formatCents(target)}
                            </Button>
                          );
                        })}
                      </div>

                      <div className="flex items-end gap-2">
                        <div className="flex-1">
                          <Input
                            label="自定义出价（元）"
                            value={bidAmountYuan}
                            onChange={(e) => {
                              setBidAmountYuan(e.target.value);
                              requestIdRef.current = crypto.randomUUID();
                            }}
                            required
                          />
                        </div>
                        <Button type="submit" variant="primary" loading={bidSubmitting}>
                          立即出价
                        </Button>
                      </div>
                    </form>
                  )}
                </div>
              )}

              {isUpcoming && (
                <Banner
                  variant="default"
                  title="拍品尚未开拍"
                  description="倒计时归零后页面将自动解锁出价面板，无需手动刷新。"
                />
              )}
            </div>
          </LayerCard>
        </div>
      </div>

      {/* 下半区：阶梯价格曲线 + 逐笔实时出价历史 */}
      <div className="grid gap-6 lg:grid-cols-12">
        <div className="lg:col-span-7">
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            <div className="grid gap-3">
              <div className="flex items-center justify-between">
                <Text as="h2" variant="heading3">
                  实时阶梯价格曲线
                </Text>
                <Text size="sm" variant="secondary">
                  悬停查看出价人昵称、本地时间与成交价
                </Text>
              </div>
              <PriceStepChart
                startPrice={auction.start_price}
                startsAt={auction.starts_at}
                points={curve}
              />
            </div>
          </LayerCard>
        </div>

        <div className="lg:col-span-5">
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            <div className="grid gap-3">
              <div className="flex items-center justify-between">
                <Text as="h2" variant="heading3">
                  逐笔出价记录
                </Text>
                <Text size="sm" variant="secondary">
                  最近 {recentBids.length} 笔
                </Text>
              </div>

              {recentBids.length > 0 ? (
                <div className="divide-kumo-line max-h-72 divide-y overflow-y-auto pr-1">
                  {recentBids.map((b, idx) => (
                    <div
                      key={b.id}
                      className="flex items-center justify-between gap-3 py-2.5 first:pt-0 last:pb-0"
                    >
                      <div className="flex items-center gap-2.5">
                        <UserAvatar
                          publicId={b.bidder_public_id}
                          nickname={b.bidder_nickname}
                          size={28}
                        />
                        <div className="grid gap-0.5">
                          <div className="text-kumo-default flex items-center gap-1.5 text-sm font-medium">
                            <span>{b.bidder_nickname}</span>
                            {idx === 0 && auction.status !== 'UNSOLD' && (
                              <Badge variant="orange">领先</Badge>
                            )}
                          </div>
                          <span className="text-kumo-subtle text-xs">
                            #{b.bid_seq} · {formatLocalDateTime(b.created_at)}
                          </span>
                        </div>
                      </div>
                      <span className="text-kumo-default font-mono text-sm font-semibold">
                        {formatCents(b.amount)}
                      </span>
                    </div>
                  ))}
                </div>
              ) : (
                <Text variant="secondary">还没有出价，成为第一位出价者吧！</Text>
              )}
            </div>
          </LayerCard>
        </div>
      </div>
    </div>
  );
}
