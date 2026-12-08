import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router';
import { Badge, Banner, Button, LayerCard, Tabs, Text } from '@cloudflare/kumo';
import { ApiError } from '@/shared/api';
import type {
  AuctionSummary,
  LedgerEntryType,
  MyBidItem,
  OrderItem,
  WalletOverview,
} from '@/shared/api';
import { formatCents, formatLocalDateTime } from '@/shared/lib/format';
import { StatusBadge, UserAvatar } from '@/shared/ui';
import { useAuth } from '@/features/auth';
import { listMyAuctions, listMyBids, listMyOrders } from '@/features/auctions';
import { getWalletOverview, topUpWallet } from '@/features/wallet';

const LEDGER_LABELS: Record<
  LedgerEntryType,
  { label: string; variant: 'success' | 'warning' | 'info' | 'orange' | 'neutral' }
> = {
  TOPUP: { label: '充值入账', variant: 'success' },
  FREEZE: { label: '出价冻结', variant: 'warning' },
  UNFREEZE: { label: '反超解冻', variant: 'info' },
  CAPTURE: { label: '成交扣款', variant: 'orange' },
  CREDIT: { label: '卖家收款', variant: 'success' },
};

export function WalletPage() {
  const { user, loading: authLoading, refreshUser } = useAuth();

  const [tab, setTab] = useState('holds');
  const [overview, setOverview] = useState<WalletOverview | null>(null);
  const [orders, setOrders] = useState<OrderItem[]>([]);
  const [myBids, setMyBids] = useState<MyBidItem[]>([]);
  const [myAuctions, setMyAuctions] = useState<AuctionSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [toppingUp, setToppingUp] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const loadAll = useCallback(async () => {
    setError(null);
    setLoading(true);
    try {
      const [w, o, b, a] = await Promise.all([
        getWalletOverview(),
        listMyOrders(),
        listMyBids(),
        listMyAuctions(),
      ]);
      setOverview(w);
      setOrders(o);
      setMyBids(b);
      setMyAuctions(a);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '加载钱包数据失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (user) {
      void loadAll();
    } else if (!authLoading) {
      setLoading(false);
    }
  }, [user, authLoading, loadAll]);

  const handleTopUp = async (amountFen: number) => {
    setError(null);
    setToppingUp(true);
    try {
      const updated = await topUpWallet(amountFen);
      setOverview(updated);
      await refreshUser();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '充值失败');
    } finally {
      setToppingUp(false);
    }
  };

  if (authLoading || loading) {
    return <Text variant="secondary">加载钱包与订单数据中…</Text>;
  }

  if (!user) {
    return (
      <LayerCard className="ring-kumo-line mx-auto max-w-md px-6 py-5 shadow-sm ring">
        <div className="grid gap-4">
          <Text as="h1" variant="heading3">
            请先登录
          </Text>
          <Text variant="secondary">登录后可查看可用余额、竞拍冻结明细、资金流水与成交订单。</Text>
          <Link to="/login">
            <Button variant="primary">前往登录</Button>
          </Link>
        </div>
      </LayerCard>
    );
  }

  const available = overview?.available_balance ?? user.available_balance;
  const frozen = overview?.frozen_balance ?? user.frozen_balance;

  return (
    <div className="grid gap-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="grid gap-1.5">
          <Text as="h1" variant="heading2">
            钱包与交易中心
          </Text>
          <Text variant="secondary">
            出价领先时自动冻结资金，被反超后毫秒级释放回可用余额，结拍后自动核销并生成唯一成交单。
          </Text>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            loading={toppingUp}
            onClick={() => handleTopUp(100_000)}
          >
            +¥1,000 演示充值
          </Button>
          <Button
            variant="primary"
            size="sm"
            loading={toppingUp}
            onClick={() => handleTopUp(500_000)}
          >
            +¥5,000 演示充值
          </Button>
        </div>
      </div>

      {error && <Banner variant="error" title="请求异常" description={error} />}

      <div className="grid gap-4 sm:grid-cols-3">
        <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
          <div className="grid gap-1.5">
            <Text variant="secondary">可用余额</Text>
            <div className="text-kumo-default font-mono text-2xl font-semibold">
              {formatCents(available)}
            </div>
          </div>
        </LayerCard>
        <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
          <div className="grid gap-1.5">
            <Text variant="secondary">竞拍冻结中</Text>
            <div className="text-kumo-warning font-mono text-2xl font-semibold">
              {formatCents(frozen)}
            </div>
          </div>
        </LayerCard>
        <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
          <div className="grid gap-1.5">
            <Text variant="secondary">账户总资产</Text>
            <div className="text-kumo-default font-mono text-2xl font-semibold">
              {formatCents(available + frozen)}
            </div>
          </div>
        </LayerCard>
      </div>

      <div className="grid gap-4">
        <Tabs
          variant="underline"
          value={tab}
          onValueChange={setTab}
          tabs={[
            { value: 'holds', label: `当前冻结 (${overview?.active_holds.length ?? 0})` },
            { value: 'ledger', label: `资金流水 (${overview?.recent_ledger.length ?? 0})` },
            { value: 'orders', label: `成交订单 (${orders.length})` },
            { value: 'bids', label: `我的出价 (${myBids.length})` },
            { value: 'auctions', label: `我发布的 (${myAuctions.length})` },
          ]}
        />

        {tab === 'holds' && (
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            {overview && overview.active_holds.length > 0 ? (
              <div className="divide-kumo-line divide-y">
                {overview.active_holds.map((hold) => (
                  <div
                    key={hold.id}
                    className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0"
                  >
                    <div className="grid gap-1">
                      <Link
                        to={`/auctions/${hold.auction_id}`}
                        className="text-kumo-default hover:text-kumo-link font-medium"
                      >
                        {hold.auction_title}
                      </Link>
                      <Text size="sm" variant="secondary">
                        更新于 {formatLocalDateTime(hold.updated_at)}
                      </Text>
                    </div>
                    <div className="flex items-center gap-3">
                      <Badge variant="warning" appearance="dot">
                        领先冻结中
                      </Badge>
                      <span className="text-kumo-default font-mono text-[0.95em] font-medium">
                        {formatCents(hold.amount)}
                      </span>
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <Text variant="secondary">当前没有冻结中的竞拍保证金。</Text>
            )}
          </LayerCard>
        )}

        {tab === 'ledger' && (
          <LayerCard className="ring-kumo-line overflow-x-auto px-5 py-4 shadow-sm ring">
            {overview && overview.recent_ledger.length > 0 ? (
              <table className="w-full text-left text-sm">
                <thead className="border-kumo-line text-kumo-subtle border-b">
                  <tr>
                    <th className="pb-2.5 font-medium">类型</th>
                    <th className="pb-2.5 font-medium">变动金额</th>
                    <th className="pb-2.5 font-medium">可用余额</th>
                    <th className="pb-2.5 font-medium">冻结余额</th>
                    <th className="pb-2.5 font-medium">关联单号</th>
                    <th className="pb-2.5 font-medium">时间</th>
                  </tr>
                </thead>
                <tbody className="divide-kumo-line divide-y">
                  {overview.recent_ledger.map((row) => {
                    const meta = LEDGER_LABELS[row.entry_type];
                    return (
                      <tr key={row.id}>
                        <td className="py-2.5">
                          <Badge variant={meta.variant}>{meta.label}</Badge>
                        </td>
                        <td className="py-2.5 font-mono text-[0.9em] font-medium">
                          {formatCents(row.amount)}
                        </td>
                        <td className="text-kumo-subtle py-2.5 font-mono text-[0.9em]">
                          {formatCents(row.available_after)}
                        </td>
                        <td className="text-kumo-subtle py-2.5 font-mono text-[0.9em]">
                          {formatCents(row.frozen_after)}
                        </td>
                        <td className="text-kumo-subtle py-2.5 font-mono text-[0.9em]">
                          {row.ref_type} #{row.ref_id}
                        </td>
                        <td className="text-kumo-subtle py-2.5">
                          {formatLocalDateTime(row.created_at)}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            ) : (
              <Text variant="secondary">暂无资金流水记录。</Text>
            )}
          </LayerCard>
        )}

        {tab === 'orders' && (
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            {orders.length > 0 ? (
              <div className="divide-kumo-line divide-y">
                {orders.map((order) => (
                  <div
                    key={order.id}
                    className="flex flex-wrap items-center justify-between gap-4 py-3 first:pt-0 last:pb-0"
                  >
                    <div className="flex items-center gap-3">
                      {order.cover_url ? (
                        <img
                          src={order.cover_url}
                          alt={order.auction_title}
                          className="ring-kumo-line h-12 w-16 rounded-md object-cover ring-1"
                        />
                      ) : (
                        <div className="bg-kumo-recessed text-kumo-subtle flex h-12 w-16 items-center justify-center rounded-md text-xs">
                          #{order.auction_id}
                        </div>
                      )}
                      <div className="grid gap-1">
                        <div className="flex items-center gap-2">
                          <Badge variant={order.role === 'BUYER' ? 'orange' : 'success'}>
                            {order.role === 'BUYER' ? '我拍到的' : '我卖出的'}
                          </Badge>
                          <Link
                            to={`/auctions/${order.auction_id}`}
                            className="text-kumo-default hover:text-kumo-link font-medium"
                          >
                            {order.auction_title}
                          </Link>
                        </div>
                        <div className="text-kumo-subtle flex items-center gap-2 text-xs">
                          <span>成交单 #{order.id}</span>
                          <span>·</span>
                          <UserAvatar
                            publicId={order.counterparty.public_id}
                            nickname={order.counterparty.nickname}
                            avatarUrl={order.counterparty.avatar_url}
                            size={16}
                          />
                          <span>
                            {order.role === 'BUYER' ? '卖家' : '中标买家'}：
                            {order.counterparty.nickname}
                          </span>
                          <span>·</span>
                          <span>{formatLocalDateTime(order.created_at)}</span>
                        </div>
                      </div>
                    </div>
                    <div className="text-kumo-default font-mono text-base font-semibold">
                      {formatCents(order.final_price)}
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <Text variant="secondary">还没有成交订单，去大厅参与竞拍吧。</Text>
            )}
          </LayerCard>
        )}

        {tab === 'bids' && (
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            {myBids.length > 0 ? (
              <div className="divide-kumo-line divide-y">
                {myBids.map((b) => (
                  <div
                    key={b.id}
                    className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0"
                  >
                    <div className="grid gap-1">
                      <div className="flex items-center gap-2">
                        <Link
                          to={`/auctions/${b.auction_id}`}
                          className="text-kumo-default hover:text-kumo-link font-medium"
                        >
                          {b.auction_title}
                        </Link>
                        <StatusBadge status={b.display_status} />
                        {b.is_leading && <Badge variant="success">当前领先</Badge>}
                      </div>
                      <Text size="sm" variant="secondary">
                        第 #{b.bid_seq} 笔出价 · {formatLocalDateTime(b.created_at)}
                      </Text>
                    </div>
                    <div className="text-right">
                      <div className="text-kumo-default font-mono text-sm font-medium">
                        我的出价 {formatCents(b.amount)}
                      </div>
                      <div className="text-kumo-subtle font-mono text-xs">
                        场次最高 {formatCents(b.current_price)}
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <Text variant="secondary">暂无出价记录。</Text>
            )}
          </LayerCard>
        )}

        {tab === 'auctions' && (
          <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
            {myAuctions.length > 0 ? (
              <div className="divide-kumo-line divide-y">
                {myAuctions.map((a) => (
                  <div
                    key={a.id}
                    className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0"
                  >
                    <div className="grid gap-1">
                      <div className="flex items-center gap-2">
                        <Link
                          to={`/auctions/${a.id}`}
                          className="text-kumo-default hover:text-kumo-link font-medium"
                        >
                          {a.title}
                        </Link>
                        <StatusBadge status={a.display_status} />
                      </div>
                      <Text size="sm" variant="secondary">
                        起拍 {formatCents(a.start_price)} · 共 {a.bid_count} 次出价
                      </Text>
                    </div>
                    <div className="text-kumo-default font-mono text-sm font-medium">
                      {a.current_price > 0 ? formatCents(a.current_price) : '暂无出价'}
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <Text variant="secondary">你还没有发布拍品。</Text>
            )}
          </LayerCard>
        )}
      </div>
    </div>
  );
}
