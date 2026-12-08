interface AuctionThumbProps {
  id: string;
  title: string;
  coverUrl?: string | null;
  size?: number;
  className?: string;
}

// 低饱和度色板：无封面图时生成克制的方形徽标缩略图，贴近 Polymarket 卡片质感。
const THUMB_THEMES: readonly { bg: string; fg: string; accent: string }[] = [
  { bg: '#eef2ff', fg: '#3730a3', accent: '#6366f1' },
  { bg: '#ecfeff', fg: '#155e75', accent: '#06b6d4' },
  { bg: '#f0fdf4', fg: '#166534', accent: '#22c55e' },
  { bg: '#fff7ed', fg: '#9a3412', accent: '#f97316' },
  { bg: '#fdf2f8', fg: '#9d174d', accent: '#ec4899' },
  { bg: '#f5f3ff', fg: '#5b21b6', accent: '#8b5cf6' },
  { bg: '#f0f9ff', fg: '#075985', accent: '#0ea5e9' },
  { bg: '#fefce8', fg: '#854d0e', accent: '#eab308' },
];

function hashString(input: string): number {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

export function AuctionThumb({
  id,
  title,
  coverUrl,
  size = 44,
  className = '',
}: AuctionThumbProps) {
  if (coverUrl) {
    return (
      <img
        src={coverUrl}
        alt={title}
        width={size}
        height={size}
        style={{ width: size, height: size }}
        className={`ring-kumo-line shrink-0 rounded-lg object-cover ring-1 ${className}`}
      />
    );
  }

  const hash = hashString(id || title || 'bidflow');
  const theme = THUMB_THEMES[hash % THUMB_THEMES.length];
  const initial = (title.trim().slice(0, 1) || 'B').toUpperCase();

  return (
    <div
      style={{
        width: size,
        height: size,
        backgroundColor: theme.bg,
        color: theme.fg,
      }}
      className={`ring-kumo-line relative flex shrink-0 items-center justify-center overflow-hidden rounded-lg font-semibold ring-1 ${className}`}
      aria-hidden="true"
    >
      <span
        style={{ backgroundColor: theme.accent }}
        className="pointer-events-none absolute -right-2 -bottom-2 h-6 w-6 rounded-full opacity-20"
      />
      <span style={{ fontSize: Math.max(14, Math.round(size * 0.42)) }}>{initial}</span>
    </div>
  );
}
