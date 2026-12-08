import { useState } from 'react';
import type { FormEvent } from 'react';
import { Link, useNavigate } from 'react-router';
import { Banner, Button, Input, LayerCard, Text } from '@cloudflare/kumo';
import { ApiError } from '@/shared/api';
import { login, useAuth } from '@/features/auth';

export function LoginPage() {
  const navigate = useNavigate();
  const { setUser } = useAuth();

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const profile = await login({ username, password });
      setUser(profile);
      navigate('/', { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError('登录失败，请稍后重试');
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
              登录 BidFlow
            </Text>
            <Text variant="secondary">
              使用站内账号登录后即可参与实时竞拍、发布拍品与管理钱包。
            </Text>
          </div>

          {error && <Banner variant="error" title="登录失败" description={error} />}

          <form onSubmit={handleSubmit} className="grid gap-4">
            <Input
              label="用户名"
              placeholder="输入用户名"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              required
              autoComplete="username"
            />
            <Input
              label="密码"
              type="password"
              placeholder="输入密码"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              autoComplete="current-password"
            />
            <Button type="submit" variant="primary" loading={submitting} className="w-full">
              登录
            </Button>
          </form>

          <div className="text-kumo-subtle text-center text-sm">
            还没有账号？{' '}
            <Link to="/register" className="text-kumo-link font-medium hover:underline">
              立即注册（赠 ¥10,000 演示余额）
            </Link>
          </div>
        </div>
      </LayerCard>
    </div>
  );
}
