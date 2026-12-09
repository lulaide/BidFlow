import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter } from 'k6/metrics';

// 高并发抢拍写压测脚本：多虚拟买家并发对同一场次出价，并穿插重复 request_id 验证幂等。
// 建议压测 MySQL 事务极限时设置 BID_RATE_USER_LIMIT=0 BID_RATE_AUCTION_LIMIT=0；
// 压测防刷限流保护时保持默认阈值即可。
// 运行示例：
//   k6 run -e BASE_URL=http://localhost:8080 scripts/loadtest/bid_race.js

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const ORIGIN = __ENV.ORIGIN || BASE_URL;

const bidCreated = new Counter('bids_created');
const bidIdempotent = new Counter('bids_idempotent');
const bidTooLow = new Counter('bids_too_low');
const bidRateLimited = new Counter('bids_rate_limited');
const bidUnexpected = new Counter('bids_unexpected_error');

export const options = {
  vus: Number(__ENV.VUS || 30),
  duration: __ENV.DURATION || '20s',
  thresholds: {
    bids_unexpected_error: ['count==0'],
  },
};

function jsonHeaders(sessionCookie) {
  const headers = {
    'Content-Type': 'application/json',
    Accept: 'application/json',
    Origin: ORIGIN,
  };
  if (sessionCookie) {
    headers.Cookie = `bidflow_session=${sessionCookie}`;
  }
  return headers;
}

export function setup() {
  const runId = Date.now();
  const sellerName = `k6s_${runId}`;
  const reg = http.post(
    `${BASE_URL}/api/auth/register`,
    JSON.stringify({ username: sellerName, nickname: 'K6Seller', password: 'Password123!' }),
    { headers: jsonHeaders() },
  );
  if (reg.status !== 201) {
    throw new Error(`setup seller register failed: ${reg.status} ${reg.body}`);
  }

  const endAt = new Date(Date.now() + 30 * 60 * 1000).toISOString();
  const createRes = http.post(
    `${BASE_URL}/api/auctions`,
    JSON.stringify({
      title: `K6 Stress Auction ${runId}`,
      description: 'Concurrent bidding stress test',
      start_price: 10000,
      min_increment: 100,
      end_at: endAt,
      enable_anti_snipe: false,
    }),
    { headers: jsonHeaders() },
  );
  if (createRes.status !== 201) {
    throw new Error(`setup auction failed: ${createRes.status} ${createRes.body}`);
  }
  const snap = createRes.json();
  return { runId, auctionId: snap.auction.id };
}

let registered = false;
let sessionCookie = '';
let lastReqId = '';
let lastAmount = 0;

export default function (data) {
  if (!registered) {
    const uname = `k6b_${data.runId}_${__VU}`;
    const reg = http.post(
      `${BASE_URL}/api/auth/register`,
      JSON.stringify({ username: uname, nickname: `K6Buyer_${__VU}`, password: 'Password123!' }),
      { headers: jsonHeaders() },
    );
    check(reg, { 'buyer registered': (r) => r.status === 201 });
    if (reg.cookies && reg.cookies.bidflow_session && reg.cookies.bidflow_session.length > 0) {
      sessionCookie = reg.cookies.bidflow_session[0].value;
    }

    // 给压测买家补充充足虚拟余额，避免压测过程中因余额耗尽提前退出。
    http.post(`${BASE_URL}/api/wallet/topup`, JSON.stringify({ amount: 50_000_000 }), {
      headers: jsonHeaders(sessionCookie),
    });
    registered = true;
  }

  // 15% 概率重放上一次成功出价的 request_id 验证幂等路径。
  let reqId = `k6-${data.runId}-${__VU}-${__ITER}`;
  let amount = 0;
  if (lastReqId && Math.random() < 0.15) {
    reqId = lastReqId;
    amount = lastAmount;
  } else {
    const detail = http.get(`${BASE_URL}/api/auctions/${data.auctionId}`);
    if (detail.status !== 200) {
      bidUnexpected.add(1);
      return;
    }
    const snap = detail.json();
    amount = snap.auction.next_min_bid + (__VU % 3) * 100;
  }

  const res = http.post(
    `${BASE_URL}/api/auctions/${data.auctionId}/bids`,
    JSON.stringify({ amount, request_id: reqId }),
    { headers: jsonHeaders(sessionCookie) },
  );

  if (res.status === 201) {
    bidCreated.add(1);
    lastReqId = reqId;
    lastAmount = amount;
  } else if (res.status === 200) {
    bidIdempotent.add(1);
  } else if (res.status === 409) {
    bidTooLow.add(1);
  } else if (res.status === 429) {
    bidRateLimited.add(1);
  } else {
    bidUnexpected.add(1);
  }

  sleep(0.02);
}
