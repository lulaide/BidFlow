import { useId } from 'react';

interface UserAvatarProps {
  publicId: string;
  nickname: string;
  avatarUrl?: string | null;
  size?: number;
  className?: string;
}

const GRADIENT_PALETTES: readonly [string, string, string][] = [
  ['#f6821f', '#ff4d6d', '#ffd166'],
  ['#2563eb', '#06b6d4', '#a855f7'],
  ['#10b981', '#14b8a6', '#3b82f6'],
  ['#ec4899', '#8b5cf6', '#f97316'],
  ['#0ea5e9', '#6366f1', '#ec4899'],
  ['#f59e0b', '#ef4444', '#8b5cf6'],
  ['#22c55e', '#eab308', '#06b6d4'],
  ['#6366f1', '#3b82f6', '#2dd4bf'],
];

function hashSeed(seed: string): number {
  let hash = 2166136261;
  for (let i = 0; i < seed.length; i++) {
    hash ^= seed.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

// UserAvatar 在未上传自定义头像时，基于 public_id 确定性渲染 Polymarket 风格的多色径向渐变头像。
export function UserAvatar({
  publicId,
  nickname,
  avatarUrl,
  size = 32,
  className = '',
}: UserAvatarProps) {
  const uid = useId().replaceAll(':', '');

  if (avatarUrl) {
    return (
      <img
        src={avatarUrl}
        alt={nickname}
        width={size}
        height={size}
        style={{ width: size, height: size }}
        className={`ring-kumo-line shrink-0 rounded-full object-cover ring-1 ${className}`}
      />
    );
  }

  const h1 = hashSeed(publicId || nickname || 'bidflow');
  const h2 = hashSeed((publicId || 'seed') + ':alt');
  const palette = GRADIENT_PALETTES[h1 % GRADIENT_PALETTES.length];
  const cx1 = 20 + (h1 % 55);
  const cy1 = 20 + ((h1 >>> 8) % 55);
  const cx2 = 25 + (h2 % 55);
  const cy2 = 25 + ((h2 >>> 8) % 55);

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      role="img"
      aria-label={nickname}
      style={{ width: size, height: size }}
      className={`ring-kumo-line shrink-0 rounded-full ring-1 ${className}`}
    >
      <defs>
        <radialGradient id={`g1-${uid}`} cx={`${cx1}%`} cy={`${cy1}%`} r="75%">
          <stop offset="0%" stopColor={palette[0]} />
          <stop offset="100%" stopColor={palette[1]} />
        </radialGradient>
        <radialGradient id={`g2-${uid}`} cx={`${cx2}%`} cy={`${cy2}%`} r="65%">
          <stop offset="0%" stopColor={palette[2]} stopOpacity="0.88" />
          <stop offset="100%" stopColor={palette[2]} stopOpacity="0" />
        </radialGradient>
      </defs>
      <rect width="64" height="64" fill={`url(#g1-${uid})`} />
      <rect width="64" height="64" fill={`url(#g2-${uid})`} />
    </svg>
  );
}
