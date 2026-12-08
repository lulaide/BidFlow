import { useState } from 'react';
import type { ChangeEvent, FormEvent } from 'react';
import { Link, useNavigate } from 'react-router';
import { Banner, Button, Input, LayerCard, Tabs, Text } from '@cloudflare/kumo';
import { ApiError } from '@/shared/api';
import { parseYuanToCents } from '@/shared/lib/format';
import { useAuth } from '@/features/auth';
import { createAuction } from '@/features/auctions';
import { uploadMedia } from '@/features/profile';

const DURATION_PRESETS = [
  { label: '3 分钟（快速演示）', minutes: 3 },
  { label: '10 分钟', minutes: 10 },
  { label: '1 小时', minutes: 60 },
  { label: '24 小时', minutes: 24 * 60 },
];

export function CreateAuctionPage() {
  const navigate = useNavigate();
  const { user, loading } = useAuth();

  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [startPriceYuan, setStartPriceYuan] = useState('100');
  const [minIncrementYuan, setMinIncrementYuan] = useState('10');
  const [startMode, setStartMode] = useState<'now' | 'scheduled'>('now');
  const [scheduledStartLocal, setScheduledStartLocal] = useState('');
  const [durationMinutes, setDurationMinutes] = useState(10);
  const [enableAntiSnipe, setEnableAntiSnipe] = useState(true);

  const [coverMediaId, setCoverMediaId] = useState<string | undefined>(undefined);
  const [coverPreviewUrl, setCoverPreviewUrl] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (loading) {
    return <Text variant="secondary">加载中…</Text>;
  }

  if (!user) {
    return (
      <LayerCard className="ring-kumo-line mx-auto max-w-md px-6 py-5 shadow-sm ring">
        <div className="grid gap-4">
          <Text as="h1" variant="heading3">
            请先登录再发布拍品
          </Text>
          <Text variant="secondary">登录后可上传商品图并设置起拍价与定时开拍时间。</Text>
          <Link to="/login">
            <Button variant="primary">前往登录</Button>
          </Link>
        </div>
      </LayerCard>
    );
  }

  const handleUploadCover = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setError(null);
    setUploading(true);
    try {
      const uploaded = await uploadMedia(file, 'AUCTION_IMAGE');
      setCoverMediaId(uploaded.id);
      setCoverPreviewUrl(uploaded.url);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '封面图上传失败');
    } finally {
      setUploading(false);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    const startPrice = parseYuanToCents(startPriceYuan);
    const minIncrement = parseYuanToCents(minIncrementYuan);
    if (!startPrice || !minIncrement) {
      setError('请输入合法的起拍价与最小加价幅度（最多两位小数）');
      return;
    }

    let startsAtIso: string | undefined;
    let baseStartMs = Date.now();
    if (startMode === 'scheduled') {
      if (!scheduledStartLocal) {
        setError('请选择定时开拍时间');
        return;
      }
      const parsed = new Date(scheduledStartLocal);
      if (Number.isNaN(parsed.getTime()) || parsed.getTime() <= Date.now()) {
        setError('定时开拍时间必须晚于当前时间');
        return;
      }
      startsAtIso = parsed.toISOString();
      baseStartMs = parsed.getTime();
    }

    const endAtIso = new Date(baseStartMs + durationMinutes * 60 * 1000).toISOString();

    setSubmitting(true);
    try {
      const created = await createAuction({
        title,
        description,
        cover_media_id: coverMediaId,
        start_price: startPrice,
        min_increment: minIncrement,
        starts_at: startsAtIso,
        end_at: endAtIso,
        enable_anti_snipe: enableAntiSnipe,
        max_extend_seconds: enableAntiSnipe ? 300 : 0,
      });
      navigate(`/auctions/${created.auction.id}`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '发布拍品失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="mx-auto grid max-w-2xl gap-6">
      <div className="grid gap-1.5">
        <Text as="h1" variant="heading2">
          发布新拍品
        </Text>
        <Text variant="secondary">
          支持立即开拍或定时开拍；定时拍品在未到开拍时间前仅展示倒计时，到点毫秒级自动开放出价。
        </Text>
      </div>

      <LayerCard className="ring-kumo-line px-6 py-5 shadow-sm ring">
        <form onSubmit={handleSubmit} className="grid gap-5">
          {error && <Banner variant="error" title="发布失败" description={error} />}

          <div className="grid gap-2">
            <span className="text-kumo-default text-sm font-medium">拍品封面图（可选）</span>
            <div className="flex flex-wrap items-center gap-4">
              {coverPreviewUrl ? (
                <img
                  src={coverPreviewUrl}
                  alt="封面预览"
                  className="ring-kumo-line h-24 w-36 rounded-lg object-cover ring-1"
                />
              ) : (
                <div className="bg-kumo-recessed text-kumo-subtle ring-kumo-line flex h-24 w-36 items-center justify-center rounded-lg text-xs ring-1">
                  暂无封面
                </div>
              )}
              <div className="grid gap-1.5">
                <Text size="sm" variant="secondary">
                  支持 PNG / JPEG / WebP，最大 5 MB，服务端自动校验真实文件头。
                </Text>
                <label className="bg-kumo-control text-kumo-default ring-kumo-line hover:bg-kumo-tint inline-flex w-fit cursor-pointer items-center rounded-md px-3 py-1.5 text-sm font-medium ring-1">
                  {uploading ? '上传中…' : '选择封面图'}
                  <input
                    type="file"
                    accept="image/png,image/jpeg,image/webp"
                    onChange={handleUploadCover}
                    disabled={uploading}
                    className="hidden"
                  />
                </label>
              </div>
            </div>
          </div>

          <Input
            label="拍品标题"
            placeholder="例如：限量机械键盘 / 复古胶片相机"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            required
          />

          <div className="grid gap-1.5">
            <label htmlFor="auction-desc" className="text-kumo-default text-sm font-medium">
              拍品描述
            </label>
            <textarea
              id="auction-desc"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="介绍拍品成色、亮点与交易说明"
              className="bg-kumo-control text-kumo-default ring-kumo-line focus:ring-kumo-focus w-full rounded-lg px-3 py-2 text-sm ring-1 focus:outline-none"
            />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <Input
              label="起拍价（元）"
              value={startPriceYuan}
              onChange={(e) => setStartPriceYuan(e.target.value)}
              required
            />
            <Input
              label="最小加价幅度（元）"
              value={minIncrementYuan}
              onChange={(e) => setMinIncrementYuan(e.target.value)}
              required
            />
          </div>

          <div className="grid gap-3">
            <span className="text-kumo-default text-sm font-medium">开拍时间设置</span>
            <Tabs
              variant="segmented"
              value={startMode}
              onValueChange={(v) => setStartMode(v as 'now' | 'scheduled')}
              tabs={[
                { value: 'now', label: '立即开拍' },
                { value: 'scheduled', label: '定时开拍' },
              ]}
            />
            {startMode === 'scheduled' && (
              <Input
                label="选择开拍时间（本地时间，提交自动转 UTC）"
                type="datetime-local"
                value={scheduledStartLocal}
                onChange={(e) => setScheduledStartLocal(e.target.value)}
                required
              />
            )}
          </div>

          <div className="grid gap-2">
            <span className="text-kumo-default text-sm font-medium">竞拍持续时长</span>
            <div className="flex flex-wrap gap-2">
              {DURATION_PRESETS.map((preset) => (
                <Button
                  key={preset.minutes}
                  type="button"
                  size="sm"
                  variant={durationMinutes === preset.minutes ? 'primary' : 'secondary'}
                  onClick={() => setDurationMinutes(preset.minutes)}
                >
                  {preset.label}
                </Button>
              ))}
            </div>
          </div>

          <label className="text-kumo-default flex items-center gap-2.5 text-sm">
            <input
              type="checkbox"
              checked={enableAntiSnipe}
              onChange={(e) => setEnableAntiSnipe(e.target.checked)}
              className="h-4 w-4 rounded"
            />
            开启防狙击延时（结拍前 30 秒内有新出价自动顺延 30 秒，最长顺延 5 分钟）
          </label>

          <div className="flex justify-end gap-2 pt-2">
            <Link to="/">
              <Button type="button" variant="secondary">
                取消
              </Button>
            </Link>
            <Button type="submit" variant="primary" loading={submitting} disabled={uploading}>
              确认发布
            </Button>
          </div>
        </form>
      </LayerCard>
    </div>
  );
}
