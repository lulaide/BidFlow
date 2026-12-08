import { useMemo } from 'react';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import { GridComponent, TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import { Chart } from '@cloudflare/kumo/components/chart';
import type { KumoChartOption } from '@cloudflare/kumo/components/chart';
import type { PriceCurvePoint } from '@/shared/api';
import { formatCents, formatLocalDateTime, formatLocalTimeOnly } from '@/shared/lib/format';

echarts.use([LineChart, GridComponent, TooltipComponent, CanvasRenderer]);

interface PriceStepChartProps {
  startPrice: number;
  startsAt: string;
  points: PriceCurvePoint[];
}

interface ChartDatum {
  value: [string, number];
  bidder: string;
  bidSeq: number;
  isoTime: string;
}

export function PriceStepChart({ startPrice, startsAt, points }: PriceStepChartProps) {
  const options = useMemo<KumoChartOption>(() => {
    const seriesData: ChartDatum[] = [
      {
        value: [formatLocalTimeOnly(startsAt), startPrice / 100],
        bidder: '起拍价',
        bidSeq: 0,
        isoTime: startsAt,
      },
      ...points.map((pt) => ({
        value: [formatLocalTimeOnly(pt.created_at), pt.amount / 100] as [string, number],
        bidder: pt.bidder_nickname,
        bidSeq: pt.bid_seq,
        isoTime: pt.created_at,
      })),
    ];

    const labels = seriesData.map((d, idx) => (idx === 0 ? '起拍' : `#${d.bidSeq}`));

    return {
      animation: true,
      animationDuration: 250,
      grid: {
        left: 64,
        right: 20,
        top: 20,
        bottom: 32,
      },
      tooltip: {
        trigger: 'axis',
        formatter: (params: unknown) => {
          const arr = Array.isArray(params) ? params : [params];
          const first = arr[0] as { dataIndex?: number } | undefined;
          const idx = first?.dataIndex ?? 0;
          const item = seriesData[idx];
          if (!item) return '';
          const title = item.bidSeq === 0 ? '起拍基线' : `第 #${item.bidSeq} 笔出价`;
          const priceStr = formatCents(Math.round(item.value[1] * 100));
          return [
            `<div style="font-weight:600;margin-bottom:4px;">${title}</div>`,
            `<div>出价人：${escapeHTML(item.bidder)}</div>`,
            `<div>价格：<b>${priceStr}</b></div>`,
            `<div style="opacity:0.75;font-size:12px;">${formatLocalDateTime(item.isoTime)}</div>`,
          ].join('');
        },
      },
      xAxis: {
        type: 'category',
        data: labels,
        boundaryGap: false,
      },
      yAxis: {
        type: 'value',
        scale: true,
        axisLabel: {
          formatter: (val: number) => `¥${val}`,
        },
      },
      series: [
        {
          name: '出价曲线',
          type: 'line',
          step: 'end',
          symbolSize: 6,
          lineStyle: {
            width: 2.5,
            color: '#f6821f',
          },
          itemStyle: {
            color: '#f6821f',
          },
          areaStyle: {
            color: 'rgba(246, 130, 31, 0.12)',
          },
          data: seriesData.map((d) => d.value[1]),
        },
      ],
    };
  }, [startPrice, startsAt, points]);

  return <Chart echarts={echarts} options={options} height={260} />;
}

function escapeHTML(raw: string): string {
  return raw
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}
