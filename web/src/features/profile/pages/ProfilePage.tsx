import { useEffect, useState } from 'react';
import type { ChangeEvent, FormEvent } from 'react';
import { Link } from 'react-router';
import { Banner, Button, Input, LayerCard, Text } from '@cloudflare/kumo';
import { ApiError } from '@/shared/api';
import { UserAvatar } from '@/shared/ui';
import { useAuth } from '@/features/auth';
import { updateProfile, uploadMedia } from '@/features/profile';

export function ProfilePage() {
  const { user, loading, setUser } = useAuth();

  const [nickname, setNickname] = useState('');
  const [previewUrl, setPreviewUrl] = useState<string | null>(null);
  const [pendingMediaId, setPendingMediaId] = useState<string | undefined>(undefined);
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);

  useEffect(() => {
    if (user) {
      setNickname(user.nickname);
      setPreviewUrl(user.avatar_url);
    }
  }, [user]);

  if (loading) {
    return <Text variant="secondary">加载账号资料中…</Text>;
  }

  if (!user) {
    return (
      <LayerCard className="ring-kumo-line mx-auto max-w-md px-6 py-5 shadow-sm ring">
        <div className="grid gap-4">
          <Text as="h1" variant="heading3">
            请先登录
          </Text>
          <Text variant="secondary">登录后可编辑公开昵称或上传自定义头像。</Text>
          <Link to="/login">
            <Button variant="primary">前往登录</Button>
          </Link>
        </div>
      </LayerCard>
    );
  }

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setError(null);
    setSuccess(null);
    setUploading(true);
    try {
      const uploaded = await uploadMedia(file, 'AVATAR');
      setPendingMediaId(uploaded.id);
      setPreviewUrl(uploaded.url);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '头像上传失败');
    } finally {
      setUploading(false);
    }
  };

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSuccess(null);
    setSaving(true);
    try {
      const updated = await updateProfile({
        nickname,
        avatar_media_id: pendingMediaId,
      });
      setUser(updated);
      setPendingMediaId(undefined);
      setSuccess('个人资料已保存');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="mx-auto grid max-w-xl gap-6">
      <div className="grid gap-1.5">
        <Text as="h1" variant="heading2">
          个人资料设置
        </Text>
        <Text variant="secondary">
          头像是可选项：未上传时基于你的公开标识{' '}
          <span className="font-mono text-[0.9em]">{user.public_id}</span> 自动生成专属渐变头像。
        </Text>
      </div>

      <LayerCard className="ring-kumo-line px-6 py-5 shadow-sm ring">
        <form onSubmit={handleSave} className="grid gap-6">
          {error && <Banner variant="error" title="操作失败" description={error} />}
          {success && <Banner variant="default" title="保存成功" description={success} />}

          <div className="flex items-center gap-4">
            <UserAvatar
              publicId={user.public_id}
              nickname={nickname || user.nickname}
              avatarUrl={previewUrl}
              size={64}
            />
            <div className="grid gap-1.5">
              <Text variant="secondary">支持 PNG / JPEG / WebP，最大 2 MB</Text>
              <label className="bg-kumo-control text-kumo-default ring-kumo-line hover:bg-kumo-tint inline-flex w-fit cursor-pointer items-center rounded-md px-3 py-1.5 text-sm font-medium ring-1">
                {uploading ? '上传中…' : '上传自定义头像'}
                <input
                  type="file"
                  accept="image/png,image/jpeg,image/webp"
                  onChange={handleFileChange}
                  disabled={uploading}
                  className="hidden"
                />
              </label>
            </div>
          </div>

          <div className="grid gap-4">
            <Input label="登录用户名" value={user.username} disabled />
            <Input
              label="公开昵称"
              value={nickname}
              onChange={(e) => setNickname(e.target.value)}
              description="历史出价记录保留出价时的昵称快照，新出价将使用更新后的昵称。"
              required
            />
          </div>

          <div className="flex justify-end">
            <Button type="submit" variant="primary" loading={saving} disabled={uploading}>
              保存修改
            </Button>
          </div>
        </form>
      </LayerCard>
    </div>
  );
}
