import { useMemo } from 'react';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import { GridComponent, TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import { Chart } from '@cloudflare/kumo/components/chart';
import type { KumoChartOption } from '@cloudflare/kumo/components/chart';
import type { PriceCurvePoint } from '@/shared/api';
import { formatLocalDateTime, formatLocalTimeOnly, formatPrice } from '@/shared/lib/format';

echarts.use([LineChart, GridComponent, TooltipComponent, CanvasRenderer]);

interface PriceStepChartProps {
  startPrice: number;
  startsAt: string;
  points: PriceCurvePoint[];
  height?: number;
}

interface ChartDatum {
  label: string;
  priceYuan: number;
  priceCents: number;
  bidder: string;
  bidSeq: number;
  isoTime: string;
}

export function PriceStepChart({
  startPrice,
  startsAt,
  points,
  height = 290,
}: PriceStepChartProps) {
  const options = useMemo<KumoChartOption>(() => {
    const seriesData: ChartDatum[] = [
      {
        label: formatLocalTimeOnly(startsAt),
        priceYuan: startPrice / 100,
        priceCents: startPrice,
        bidder: '起拍价',
        bidSeq: 0,
        isoTime: startsAt,
      },
      ...points.map((pt) => ({
        label: formatLocalTimeOnly(pt.created_at),
        priceYuan: pt.amount / 100,
        priceCents: pt.amount,
        bidder: pt.bidder_nickname,
        bidSeq: pt.bid_seq,
        isoTime: pt.created_at,
      })),
    ];

    const values = seriesData.map((d) => d.priceYuan);
    const minVal = Math.min(...values);
    const maxVal = Math.max(...values);
    const pad = maxVal === minVal ? Math.max(10, minVal * 0.08) : (maxVal - minVal) * 0.14;

    return {
      animation: true,
      animationDuration: 220,
      grid: {
        left: 12,
        right: 68,
        top: 16,
        bottom: 28,
      },
      tooltip: {
        trigger: 'axis',
        backgroundColor: '#111827',
        borderColor: '#1f2937',
        borderWidth: 1,
        padding: [8, 12],
        textStyle: {
          color: '#f9fafb',
          fontSize: 12,
        },
        axisPointer: {
          type: 'line',
          lineStyle: {
            color: '#94a3b8',
            width: 1,
            type: 'dashed',
          },
        },
        formatter: (params: unknown) => {
          const arr = Array.isArray(params) ? params : [params];
          const first = arr[0] as { dataIndex?: number } | undefined;
          const idx = first?.dataIndex ?? 0;
          const item = seriesData[idx];
          if (!item) return '';
          const priceStr = formatPrice(item.priceCents);
          const subtitle =
            item.bidSeq === 0 ? '开拍起价' : `${escapeHTML(item.bidder)} · #${item.bidSeq}`;
          return [
            `<div style="font-size:14px;font-weight:600;font-variant-numeric:tabular-nums;margin-bottom:2px;">${priceStr}</div>`,
            `<div style="color:#d1d5db;">${subtitle}</div>`,
            `<div style="color:#9ca3af;font-size:11px;margin-top:2px;">${formatLocalDateTime(item.isoTime)}</div>`,
          ].join('');
        },
      },
      xAxis: {
        type: 'category',
        data: seriesData.map((d) => d.label),
        boundaryGap: false,
        axisLine: { show: false },
        axisTick: { show: false },
        axisLabel: {
          color: '#6b7280',
          fontSize: 11,
          margin: 10,
        },
      },
      yAxis: {
        type: 'value',
        position: 'right',
        min: Math.max(0, Math.floor(minVal - pad)),
        max: Math.ceil(maxVal + pad),
        splitNumber: 4,
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: {
          lineStyle: {
            color: 'rgba(148, 163, 184, 0.22)',
            type: 'dashed',
          },
        },
        axisLabel: {
          color: '#6b7280',
          fontSize: 11,
          formatter: (val: number) => `¥${val.toLocaleString('zh-CN')}`,
        },
      },
      series: [
        {
          name: '价格走势',
          type: 'line',
          step: 'end',
          showSymbol: seriesData.length <= 2,
          symbol: 'circle',
          symbolSize: 6,
          lineStyle: {
            width: 2.2,
            color: '#2563eb',
          },
          itemStyle: {
            color: '#2563eb',
            borderColor: '#ffffff',
            borderWidth: 2,
          },
          areaStyle: {
            color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
              { offset: 0, color: 'rgba(37, 99, 235, 0.16)' },
              { offset: 1, color: 'rgba(37, 99, 235, 0.01)' },
            ]),
          },
          data: values,
        },
      ],
    };
  }, [startPrice, startsAt, points]);

  return <Chart echarts={echarts} options={options} height={height} />;
}

function escapeHTML(raw: string): string {
  return raw
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}
