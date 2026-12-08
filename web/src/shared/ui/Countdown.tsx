import { useEffect, useRef, useState } from 'react';
import { formatCountdown } from '@/shared/lib/format';

interface CountdownProps {
  targetIso: string;
  serverOffsetMs: number;
  onReached?: () => void;
  className?: string;
}

// Countdown 使用服务端时间偏移（serverNow - localNow）校准本地倒计时，消除客户端时钟漂移。
export function Countdown({
  targetIso,
  serverOffsetMs,
  onReached,
  className = '',
}: CountdownProps) {
  const targetMs = Date.parse(targetIso);
  const [remainingMs, setRemainingMs] = useState(() =>
    Math.max(0, targetMs - (Date.now() + serverOffsetMs)),
  );
  const firedRef = useRef(false);

  useEffect(() => {
    firedRef.current = false;
    const tick = () => {
      const next = Math.max(0, targetMs - (Date.now() + serverOffsetMs));
      setRemainingMs(next);
      if (next === 0 && !firedRef.current) {
        firedRef.current = true;
        onReached?.();
      }
    };
    tick();
    const timer = window.setInterval(tick, 500);
    return () => window.clearInterval(timer);
  }, [targetMs, serverOffsetMs, onReached]);

  return (
    <span className={`font-mono text-[0.9em] tabular-nums ${className}`}>
      {formatCountdown(remainingMs)}
    </span>
  );
}
