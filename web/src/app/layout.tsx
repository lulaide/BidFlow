import { Link, NavLink, Outlet, useNavigate } from 'react-router';
import { Banner, Button } from '@cloudflare/kumo';
import { formatCents } from '@/shared/lib/format';
import { UserAvatar } from '@/shared/ui';
import { useAuth } from '@/features/auth';

export function RootLayout() {
  const navigate = useNavigate();
  const { user, loading, sessionDegraded, logoutUser } = useAuth();

  const handleLogout = async () => {
    try {
      await logoutUser();
      navigate('/');
    } catch {
      // ignore logout error during network outage
    }
  };

  const navClass = ({ isActive }: { isActive: boolean }) =>
    `rounded-md px-2.5 py-1.5 text-sm font-medium ${
      isActive
        ? 'bg-kumo-tint text-kumo-default'
        : 'text-kumo-subtle hover:bg-kumo-tint hover:text-kumo-default'
    }`;

  return (
    <div className="bg-kumo-canvas text-kumo-default min-h-screen">
      <header className="border-kumo-line bg-kumo-base sticky top-0 z-10 border-b">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-6 py-3">
          <div className="flex items-center gap-6">
            <Link to="/" className="text-kumo-default text-base font-semibold">
              BidFlow
            </Link>
            <nav className="flex items-center gap-1">
              <NavLink to="/" end className={navClass}>
                拍品大厅
              </NavLink>
              <NavLink to="/auctions/new" className={navClass}>
                发布拍品
              </NavLink>
              <NavLink to="/wallet" className={navClass}>
                钱包与订单
              </NavLink>
            </nav>
          </div>

          <div className="flex items-center gap-3">
            {loading ? null : user ? (
              <>
                <Link
                  to="/wallet"
                  className="bg-kumo-recessed text-kumo-default hover:bg-kumo-tint hidden rounded-md px-2.5 py-1 font-mono text-xs font-medium sm:inline-block"
                >
                  可用 {formatCents(user.available_balance)}
                </Link>
                <Link
                  to="/profile"
                  className="text-kumo-default hover:bg-kumo-tint flex items-center gap-2 rounded-md px-2 py-1 text-sm"
                >
                  <UserAvatar
                    publicId={user.public_id}
                    nickname={user.nickname}
                    avatarUrl={user.avatar_url}
                    size={26}
                  />
                  <span className="max-w-28 truncate font-medium">{user.nickname}</span>
                </Link>
                <Button size="sm" variant="ghost" onClick={handleLogout}>
                  退出
                </Button>
              </>
            ) : (
              <>
                <Link to="/login">
                  <Button size="sm" variant="ghost">
                    登录
                  </Button>
                </Link>
                <Link to="/register">
                  <Button size="sm" variant="primary">
                    注册
                  </Button>
                </Link>
              </>
            )}
          </div>
        </div>
      </header>

      <main className="mx-auto grid max-w-6xl gap-6 px-6 py-8">
        {sessionDegraded && (
          <Banner
            variant="alert"
            title="会话服务暂时降级"
            description="Redis 会话读取暂时不可用，当前自动切换为访客浏览模式；公开大厅、详情与实时推送照常可用。"
          />
        )}
        <Outlet />
      </main>
    </div>
  );
}
