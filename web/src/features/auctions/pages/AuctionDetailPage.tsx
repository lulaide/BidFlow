import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { Link, useParams } from 'react-router';
import { Badge, Banner, Button, Tabs, Text } from '@cloudflare/kumo';
import { ArrowLeftIcon, ClockIcon, LightningIcon, ShieldCheckIcon } from '@phosphor-icons/react';
import { ApiError, subscribeAuctionEvents } from '@/shared/api';
import type {
  AuctionDetailSnapshot,
  BidItem,
  PriceCurvePoint,
  SSEConnectionStatus,
} from '@/shared/api';
import {
  formatCents,
  formatLocalDateTime,
  formatPrice,
  formatRelativeTime,
  parseYuanToCents,
} from '@/shared/lib/format';
import { AuctionThumb, Countdown, StatusBadge, UserAvatar } from '@/shared/ui';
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

  const [activeTab, setActiveTab] = useState('bids');
  const [bidAmountYuan, setBidAmountYuan] = useState('');
  const [bidSubmitting, setBidSubmitting] = useState(false);
  const [bidFeedback, setBidFeedback] = useState<{
    kind: 'success' | 'error';
    message: string;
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
      setBidAmountYuan((snap.auction.next_min_bid / 100).toFixed(2).replace(/\.00$/, ''));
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

  // 订阅该场次的实时事件流（按 seq 去重，断线重连后自动补齐）。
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

        setBidAmountYuan((ev.next_min_bid / 100).toFixed(2).replace(/\.00$/, ''));
        requestIdRef.current = crypto.randomUUID();

        if (ev.extended) {
          setSnipeFlash(true);
          window.setTimeout(() => setSnipeFlash(false), 4000);
        }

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
        kind: 'success',
        message: res.extended
          ? `已出价 ${formatPrice(res.bid.amount)}，结拍时间已顺延 30 秒。`
          : `已出价 ${formatPrice(res.bid.amount)}，当前由你领先。`,
      });
      await refreshUser();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code !== 'SERVICE_UNAVAILABLE') {
          requestIdRef.current = crypto.randomUUID();
        }
        setBidFeedback({ kind: 'error', message: err.message });
      } else {
        setBidFeedback({ kind: 'error', message: '网络波动，请稍后重试。' });
      }
    } finally {
      setBidSubmitting(false);
    }
  };

  const handleFormSubmit = (e: FormEvent) => {
    e.preventDefault();
    const cents = parseYuanToCents(bidAmountYuan);
    if (!cents) {
      setBidFeedback({ kind: 'error', message: '请输入有效的出价金额（最多两位小数）。' });
      return;
    }
    void submitBidAmount(cents);
  };

  if (loading) {
    return (
      <div className="grid gap-6 lg:grid-cols-12">
        <div className="grid gap-4 lg:col-span-8">
          <div className="skeleton ring-kumo-line h-20 rounded-xl ring-1" />
          <div className="skeleton ring-kumo-line h-96 rounded-xl ring-1" />
        </div>
        <div className="skeleton ring-kumo-line h-96 rounded-xl ring-1 lg:col-span-4" />
      </div>
    );
  }

  if (error || !snapshot) {
    return (
      <div className="grid gap-4">
        <Banner variant="error" title="无法打开拍品" description={error ?? '拍品不存在'} />
        <Link to="/">
          <Button variant="secondary" icon={<ArrowLeftIcon size={14} />}>
            返回市场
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
  const priceDelta =
    auction.current_price > auction.start_price ? auction.current_price - auction.start_price : 0;
  const deltaPct =
    priceDelta > 0 && auction.start_price > 0
      ? ((priceDelta / auction.start_price) * 100).toFixed(1)
      : null;

  const parsedBidCents = parseYuanToCents(bidAmountYuan);
  const requiredFreezeCents = parsedBidCents
    ? isLeading
      ? Math.max(0, parsedBidCents - auction.current_price)
      : parsedBidCents
    : null;
  const insufficientBalance = Boolean(
    user && requiredFreezeCents !== null && requiredFreezeCents > user.available_balance,
  );
  const belowMinBid = Boolean(parsedBidCents !== null && parsedBidCents < auction.next_min_bid);

  return (
    <div className="grid gap-5">
      {/* 精简面包屑（仅在断线重连时轻提示，正常状态零噪音） */}
      <div className="flex items-center justify-between gap-3">
        <Link
          to="/"
          className="text-kumo-subtle hover:text-kumo-default inline-flex items-center gap-1.5 text-sm font-medium"
        >
          <ArrowLeftIcon size={14} />
          返回市场
        </Link>
        {sseStatus === 'reconnecting' && (
          <Badge variant="warning" appearance="dot">
            正在重新连接…
          </Badge>
        )}
      </div>

      {snipeFlash && (
        <Banner
          variant="alert"
          icon={<LightningIcon size={16} />}
          title="结拍顺延 +30 秒"
          description="临近结束产生新出价，本场结拍时间已自动顺延。"
        />
      )}

      {/* Polymarket 双栏布局：左 8 栏（标头 + 实时行情图 + Tab 记录/详情） | 右 4 栏（粘性出价单） */}
      <div className="grid items-start gap-6 lg:grid-cols-12">
        {/* 左主栏 */}
        <div className="grid gap-5 lg:col-span-8">
          {/* 标头区：56px 方形图 + 标题 + 核心元信息 */}
          <div className="flex items-start gap-4">
            <AuctionThumb
              id={auction.id}
              title={auction.title}
              coverUrl={auction.cover_url}
              size={56}
            />
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2.5">
                <h1 className="text-kumo-default text-xl leading-snug font-semibold sm:text-2xl">
                  {auction.title}
                </h1>
                <StatusBadge status={auction.display_status} />
              </div>

              <div className="text-kumo-subtle mt-2 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
                <div className="flex items-center gap-1.5">
                  <UserAvatar
                    publicId={auction.seller.public_id}
                    nickname={auction.seller.nickname}
                    avatarUrl={auction.seller.avatar_url}
                    size={18}
                  />
                  <span>{auction.seller.nickname}</span>
                </div>
                <span className="tabular-nums">{auction.bid_count} 笔出价</span>
                {(isLive || isUpcoming) && (
                  <span className="text-kumo-default inline-flex items-center gap-1 font-medium">
                    <ClockIcon size={13} className="text-kumo-subtle" />
                    {isUpcoming ? '距开拍 ' : '距结拍 '}
                    <Countdown
                      targetIso={isUpcoming ? auction.starts_at : auction.end_at}
                      serverOffsetMs={serverOffsetMs}
                      onReached={() => {
                        setSnapshot((prev) => {
                          if (!prev) return prev;
                          if (isUpcoming) {
                            return {
                              ...prev,
                              auction: { ...prev.auction, display_status: 'LIVE' },
                            };
                          }
                          if (prev.auction.status === 'OPEN') {
                            return {
                              ...prev,
                              auction: { ...prev.auction, display_status: 'SETTLING' },
                            };
                          }
                          return prev;
                        });
                      }}
                    />
                  </span>
                )}
              </div>
            </div>
          </div>

          {/* 首屏价格 + 实时阶梯走势图 */}
          <div className="bg-kumo-base ring-kumo-line rounded-xl p-5 shadow-xs ring-1">
            <div className="mb-3 flex flex-wrap items-end justify-between gap-4">
              <div className="grid gap-1">
                <span className="text-kumo-subtle text-xs">
                  {auction.current_price > 0 ? '当前最高出价' : '起拍价'}
                </span>
                <div className="flex flex-wrap items-baseline gap-2.5">
                  <span className="text-kumo-default font-mono text-3xl font-semibold tabular-nums">
                    {formatPrice(currentDisplayPrice)}
                  </span>
                  {priceDelta > 0 && deltaPct && (
                    <span className="text-kumo-success font-mono text-sm font-medium tabular-nums">
                      +{formatPrice(priceDelta)} (+{deltaPct}%)
                    </span>
                  )}
                </div>
              </div>

              <div className="text-kumo-subtle flex flex-wrap items-center gap-4 text-xs">
                <span>
                  起拍{' '}
                  <strong className="text-kumo-default font-mono font-medium">
                    {formatPrice(auction.start_price)}
                  </strong>
                </span>
                <span>
                  加价幅度{' '}
                  <strong className="text-kumo-default font-mono font-medium">
                    {formatPrice(auction.min_increment)}
                  </strong>
                </span>
                {auction.max_end_at !== auction.end_at && (
                  <span className="inline-flex items-center gap-1">
                    <ShieldCheckIcon size={13} />
                    防狙击延时
                  </span>
                )}
              </div>
            </div>

            <PriceStepChart
              startPrice={auction.start_price}
              startsAt={auction.starts_at}
              points={curve}
              height={300}
            />
          </div>

          {/* 图表下方 Tab：出价记录 / 拍品详情 */}
          <div className="bg-kumo-base ring-kumo-line rounded-xl p-5 shadow-xs ring-1">
            <Tabs
              variant="underline"
              value={activeTab}
              onValueChange={setActiveTab}
              tabs={[
                { value: 'bids', label: `出价记录 (${recentBids.length})` },
                { value: 'details', label: '拍品详情与规则' },
              ]}
            />

            {activeTab === 'bids' && (
              <div className="mt-4">
                {recentBids.length > 0 ? (
                  <div className="divide-kumo-line divide-y">
                    {recentBids.map((b, idx) => {
                      const prevAmount =
                        idx < recentBids.length - 1
                          ? recentBids[idx + 1].amount
                          : auction.start_price;
                      const stepDiff = b.amount - prevAmount;
                      return (
                        <div
                          key={b.id}
                          className="flex items-center justify-between gap-3 py-3 first:pt-1 last:pb-0"
                        >
                          <div className="flex min-w-0 items-center gap-3">
                            <UserAvatar
                              publicId={b.bidder_public_id}
                              nickname={b.bidder_nickname}
                              size={30}
                            />
                            <div className="min-w-0">
                              <div className="flex items-center gap-2">
                                <span className="text-kumo-default truncate text-sm font-medium">
                                  {b.bidder_nickname}
                                </span>
                                {idx === 0 && auction.status !== 'UNSOLD' && (
                                  <Badge variant="success">领先</Badge>
                                )}
                              </div>
                              <div
                                className="text-kumo-subtle text-xs"
                                title={formatLocalDateTime(b.created_at)}
                              >
                                {formatRelativeTime(b.created_at)}
                              </div>
                            </div>
                          </div>

                          <div className="text-right">
                            <div className="text-kumo-default font-mono text-sm font-semibold tabular-nums">
                              {formatPrice(b.amount)}
                            </div>
                            {stepDiff > 0 && idx < recentBids.length - 1 && (
                              <div className="text-kumo-success font-mono text-xs tabular-nums">
                                +{formatPrice(stepDiff)}
                              </div>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                ) : (
                  <div className="text-kumo-subtle py-6 text-center text-sm">
                    暂无人出价，出第一口价锁定领先位置。
                  </div>
                )}
              </div>
            )}

            {activeTab === 'details' && (
              <div className="mt-4 grid gap-5">
                {auction.cover_url && (
                  <img
                    src={auction.cover_url}
                    alt={auction.title}
                    className="ring-kumo-line max-h-80 w-full rounded-lg object-cover ring-1"
                  />
                )}
                <div className="grid gap-1.5">
                  <Text as="h3" variant="heading3">
                    拍品说明
                  </Text>
                  <p className="text-kumo-subtle text-sm leading-relaxed whitespace-pre-wrap">
                    {auction.description || '卖家未填写额外说明。'}
                  </p>
                </div>

                <dl className="border-kumo-line grid gap-3 border-t pt-4 text-sm sm:grid-cols-2">
                  <div className="flex justify-between gap-2">
                    <dt className="text-kumo-subtle">起拍价</dt>
                    <dd className="text-kumo-default font-mono font-medium">
                      {formatCents(auction.start_price)}
                    </dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-kumo-subtle">最小加价</dt>
                    <dd className="text-kumo-default font-mono font-medium">
                      {formatCents(auction.min_increment)}
                    </dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-kumo-subtle">开拍时间</dt>
                    <dd className="text-kumo-default font-mono text-[0.9em]">
                      {formatLocalDateTime(auction.starts_at)}
                    </dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-kumo-subtle">结拍时间</dt>
                    <dd className="text-kumo-default font-mono text-[0.9em]">
                      {formatLocalDateTime(auction.end_at)}
                    </dd>
                  </div>
                </dl>
              </div>
            )}
          </div>
        </div>

        {/* 右侧粘性出价单（Polymarket Trade Ticket） */}
        <aside className="lg:sticky lg:top-20 lg:col-span-4">
          <div className="bg-kumo-base ring-kumo-line grid gap-4 rounded-xl p-5 shadow-sm ring-1">
            <div className="border-kumo-line flex items-center justify-between border-b pb-3">
              <span className="text-kumo-default text-base font-semibold">
                {isLive ? '参与出价' : isUpcoming ? '即将开拍' : '拍卖结果'}
              </span>
              {isLive ? (
                <span className="text-kumo-subtle inline-flex items-center gap-1 text-xs">
                  <ClockIcon size={13} />
                  <Countdown
                    targetIso={auction.end_at}
                    serverOffsetMs={serverOffsetMs}
                    className="text-kumo-default font-medium"
                  />
                </span>
              ) : (
                <StatusBadge status={auction.display_status} />
              )}
            </div>

            {/* 当前领先者条 */}
            <div className="bg-kumo-recessed flex items-center justify-between gap-2 rounded-lg px-3 py-2.5 text-sm">
              <div className="flex min-w-0 items-center gap-2">
                {auction.leader ? (
                  <>
                    <UserAvatar
                      publicId={auction.leader.public_id}
                      nickname={auction.leader.nickname}
                      avatarUrl={auction.leader.avatar_url}
                      size={22}
                    />
                    <span className="text-kumo-default truncate font-medium">
                      {auction.leader.nickname}
                    </span>
                    {isLeading && <Badge variant="success">你正领先</Badge>}
                  </>
                ) : (
                  <span className="text-kumo-subtle">等待首位出价者</span>
                )}
              </div>
              <span className="text-kumo-default shrink-0 font-mono text-sm font-semibold tabular-nums">
                {formatPrice(currentDisplayPrice)}
              </span>
            </div>

            {/* 结拍状态 */}
            {auction.status === 'SOLD' && (
              <div className="bg-kumo-recessed grid gap-1 rounded-lg px-3.5 py-3 text-sm">
                <div className="text-kumo-default font-medium">
                  {isLeading ? '恭喜你成功拍下本品' : '本场已结拍成交'}
                </div>
                <div className="text-kumo-subtle text-xs">
                  成交价 {formatCents(auction.current_price)} · 中标者{' '}
                  {auction.leader?.nickname ?? ''}
                </div>
              </div>
            )}

            {auction.status === 'UNSOLD' && (
              <div className="bg-kumo-recessed grid gap-1 rounded-lg px-3.5 py-3 text-sm">
                <div className="text-kumo-default font-medium">本场已流拍</div>
                <div className="text-kumo-subtle text-xs">结拍前未产生有效出价。</div>
              </div>
            )}

            {isUpcoming && (
              <div className="bg-kumo-recessed grid gap-2 rounded-lg px-3.5 py-3 text-sm">
                <div className="text-kumo-default font-medium">距离开拍</div>
                <div className="text-kumo-info font-mono text-xl font-semibold">
                  <Countdown targetIso={auction.starts_at} serverOffsetMs={serverOffsetMs} />
                </div>
                <div className="text-kumo-subtle text-xs">到点后将自动开放出价。</div>
              </div>
            )}

            {/* 进行中出价单 */}
            {isLive &&
              (!user ? (
                <div className="grid gap-3 pt-1">
                  <p className="text-kumo-subtle text-sm">
                    登录后即可参与实时出价并查看资金冻结明细。
                  </p>
                  <Link to="/login">
                    <Button variant="primary" className="w-full">
                      登录后出价
                    </Button>
                  </Link>
                </div>
              ) : isSeller ? (
                <div className="bg-kumo-recessed text-kumo-subtle rounded-lg px-3.5 py-3 text-sm">
                  你是本场拍品的发布者，不能对自己的拍品出价。
                </div>
              ) : (
                <form onSubmit={handleFormSubmit} className="grid gap-4">
                  {/* 金额输入框 */}
                  <div className="grid gap-1.5">
                    <div className="flex items-center justify-between text-xs">
                      <label htmlFor="bid-input" className="text-kumo-subtle font-medium">
                        出价金额
                      </label>
                      <span className="text-kumo-subtle font-mono tabular-nums">
                        可用 {formatPrice(user.available_balance)}
                      </span>
                    </div>

                    <div className="bg-kumo-control ring-kumo-line focus-within:ring-kumo-focus flex items-center gap-2 rounded-lg px-3 py-2.5 ring-1">
                      <span className="text-kumo-subtle font-mono text-lg font-medium">¥</span>
                      <input
                        id="bid-input"
                        type="text"
                        inputMode="decimal"
                        value={bidAmountYuan}
                        onChange={(e) => {
                          setBidAmountYuan(e.target.value);
                          setBidFeedback(null);
                          requestIdRef.current = crypto.randomUUID();
                        }}
                        className="text-kumo-default w-full bg-transparent text-right font-mono text-xl font-semibold tabular-nums focus:outline-none"
                        required
                      />
                    </div>

                    {/* 快捷加价档位 */}
                    <div className="grid grid-cols-3 gap-2 pt-1">
                      {[1, 2, 5].map((mult) => {
                        const target =
                          auction.bid_count === 0
                            ? auction.start_price + (mult - 1) * auction.min_increment
                            : auction.current_price + mult * auction.min_increment;
                        const label =
                          auction.bid_count === 0 && mult === 1
                            ? '起拍价'
                            : `+${formatPrice(mult * auction.min_increment)}`;
                        return (
                          <button
                            key={mult}
                            type="button"
                            onClick={() => {
                              setBidAmountYuan((target / 100).toFixed(2).replace(/\.00$/, ''));
                              setBidFeedback(null);
                              requestIdRef.current = crypto.randomUUID();
                            }}
                            className="bg-kumo-recessed text-kumo-default ring-kumo-line hover:bg-kumo-tint cursor-pointer rounded-lg px-2 py-1.5 font-mono text-xs font-medium tabular-nums ring-1"
                          >
                            {label}
                          </button>
                        );
                      })}
                    </div>
                  </div>

                  {/* 透明费用汇总（类似 Polymarket 下单明细） */}
                  <div className="border-kumo-line grid gap-2 border-t pt-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="text-kumo-subtle">最低可出价</span>
                      <span className="text-kumo-default font-mono font-medium tabular-nums">
                        {formatPrice(auction.next_min_bid)}
                      </span>
                    </div>
                    <div className="flex items-center justify-between">
                      <span className="text-kumo-subtle">
                        {isLeading ? '本次需补冻差额' : '本次需冻结资金'}
                      </span>
                      <span className="text-kumo-default font-mono font-medium tabular-nums">
                        {requiredFreezeCents !== null ? formatCents(requiredFreezeCents) : '—'}
                      </span>
                    </div>
                    <div className="flex items-center justify-between">
                      <span className="text-kumo-subtle">出价后剩余可用</span>
                      <span
                        className={`font-mono font-medium tabular-nums ${
                          insufficientBalance ? 'text-kumo-danger' : 'text-kumo-default'
                        }`}
                      >
                        {requiredFreezeCents !== null
                          ? formatCents(user.available_balance - requiredFreezeCents)
                          : '—'}
                      </span>
                    </div>
                  </div>

                  {bidFeedback && (
                    <div
                      className={`rounded-lg px-3 py-2 text-xs font-medium ${
                        bidFeedback.kind === 'success'
                          ? 'bg-kumo-recessed text-kumo-success'
                          : 'bg-kumo-recessed text-kumo-danger'
                      }`}
                    >
                      {bidFeedback.message}
                    </div>
                  )}

                  <Button
                    type="submit"
                    variant="primary"
                    loading={bidSubmitting}
                    disabled={insufficientBalance || belowMinBid || parsedBidCents === null}
                    className="w-full"
                  >
                    {insufficientBalance
                      ? '可用余额不足'
                      : belowMinBid
                        ? `需不低于 ${formatPrice(auction.next_min_bid)}`
                        : parsedBidCents
                          ? `确认出价 ${formatPrice(parsedBidCents)}`
                          : '确认出价'}
                  </Button>

                  <p className="text-kumo-subtle text-center text-xs">
                    出价后将冻结对应保证金；若被其他买家反超，冻结资金自动退回余额。
                  </p>
                </form>
              ))}
          </div>
        </aside>
      </div>
    </div>
  );
}
