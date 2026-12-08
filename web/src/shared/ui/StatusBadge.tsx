import { Badge } from '@cloudflare/kumo';
import type { DisplayStatus } from '@/shared/api';

interface StatusBadgeProps {
  status: DisplayStatus;
}

const STATUS_META: Record<
  DisplayStatus,
  {
    label: string;
    variant: 'success' | 'info' | 'warning' | 'orange' | 'neutral';
    appearance: 'dot' | 'filled';
  }
> = {
  LIVE: { label: '竞拍中', variant: 'success', appearance: 'dot' },
  UPCOMING: { label: '即将开拍', variant: 'info', appearance: 'dot' },
  SETTLING: { label: '结拍结算中', variant: 'warning', appearance: 'dot' },
  SOLD: { label: '已成交', variant: 'orange', appearance: 'filled' },
  UNSOLD: { label: '已流拍', variant: 'neutral', appearance: 'filled' },
};

export function StatusBadge({ status }: StatusBadgeProps) {
  const meta = STATUS_META[status] ?? STATUS_META.UNSOLD;
  return (
    <Badge variant={meta.variant} appearance={meta.appearance}>
      {meta.label}
    </Badge>
  );
}
