import { useState } from 'react';
import type { FormEvent } from 'react';
import { Link, useNavigate } from 'react-router';
import { Banner, Button, Input, LayerCard, Text } from '@cloudflare/kumo';
import { ApiError } from '@/shared/api';
import { register, useAuth } from '@/features/auth';

export function RegisterPage() {
  const navigate = useNavigate();
  const { setUser } = useAuth();

  const [username, setUsername] = useState('');
  const [nickname, setNickname] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const profile = await register({ username, nickname, password });
      setUser(profile);
      navigate('/', { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError('注册失败，请稍后重试');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="mx-auto max-w-md pt-6">
      <LayerCard className="ring-kumo-line px-6 py-5 shadow-sm ring">
        <div className="grid gap-6">
          <div className="grid gap-1.5">
            <Text as="h1" variant="heading2">
              创建账号
            </Text>
            <Text variant="secondary">
              注册自动初始化站内虚拟钱包并赠送 ¥10,000.00 测试金，默认生成专属渐变头像。
            </Text>
          </div>

          {error && <Banner variant="error" title="注册失败" description={error} />}

          <form onSubmit={handleSubmit} className="grid gap-4">
            <Input
              label="用户名"
              placeholder="3-32 位字母、数字或下划线"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              required
              autoComplete="username"
            />
            <Input
              label="公开昵称"
              placeholder="在竞拍记录中展示的昵称"
              value={nickname}
              onChange={(e) => setNickname(e.target.value)}
              required
            />
            <Input
              label="密码"
              type="password"
              placeholder="至少 8 位字符"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              autoComplete="new-password"
            />
            <Button type="submit" variant="primary" loading={submitting} className="w-full">
              注册并进入大厅
            </Button>
          </form>

          <div className="text-kumo-subtle text-center text-sm">
            已有账号？{' '}
            <Link to="/login" className="text-kumo-link font-medium hover:underline">
              直接登录
            </Link>
          </div>
        </div>
      </LayerCard>
    </div>
  );
}
