import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate } from 'k6/metrics';

// 热点拍品详情（Redis Cache-Aside + singleflight）与 ZSET 热榜读压测脚本。
// 运行示例：
//   k6 run -e BASE_URL=http://localhost:8080 -e AUCTION_ID=1 scripts/loadtest/hot_read.js

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const AUCTION_ID = __ENV.AUCTION_ID || '';

const cacheHitRate = new Rate('auction_detail_cache_hit');

export const options = {
  stages: [
    { duration: '10s', target: 50 },
    { duration: '20s', target: 100 },
    { duration: '5s', target: 0 },
  ],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<50', 'p(99)<120'],
  },
};

export function setup() {
  if (AUCTION_ID) {
    return { auctionId: AUCTION_ID };
  }
  const res = http.get(`${BASE_URL}/api/auctions?status=LIVE&page_size=1`);
  const body = res.json();
  if (!body || !body.items || body.items.length === 0) {
    throw new Error('No LIVE auction found; pass -e AUCTION_ID=<id> or start demobot first');
  }
  return { auctionId: body.items[0].id };
}

export default function (data) {
  const detailRes = http.get(`${BASE_URL}/api/auctions/${data.auctionId}`);
  const okDetail = check(detailRes, {
    'detail status 200': (r) => r.status === 200,
  });
  if (okDetail) {
    const body = detailRes.json();
    cacheHitRate.add(Boolean(body && body.cache_hit));
  }

  const hotRes = http.get(`${BASE_URL}/api/auctions/hot?limit=10`);
  check(hotRes, {
    'hot rank status 200': (r) => r.status === 200,
  });

  sleep(0.05);
}
