import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { Link, NavLink, Outlet, useNavigate, useSearchParams } from 'react-router';
import { Banner, Button } from '@cloudflare/kumo';
import { MagnifyingGlassIcon, SignOutIcon, XIcon } from '@phosphor-icons/react';
import { formatCents } from '@/shared/lib/format';
import { UserAvatar } from '@/shared/ui';
import { useAuth } from '@/features/auth';

export function RootLayout() {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const { user, loading, sessionDegraded, logoutUser } = useAuth();
  const [searchText, setSearchText] = useState(searchParams.get('q') ?? '');

  useEffect(() => {
    setSearchText(searchParams.get('q') ?? '');
  }, [searchParams]);

  const handleSearch = (e: FormEvent) => {
    e.preventDefault();
    const q = searchText.trim();
    if (q) {
      navigate(`/?q=${encodeURIComponent(q)}`);
    } else {
      navigate('/');
    }
  };

  const handleClearSearch = () => {
    setSearchText('');
    navigate('/');
  };

  const handleLogout = async () => {
    try {
      await logoutUser();
      navigate('/');
    } catch {
      // 网络波动时忽略登出错误，本地状态已清理。
    }
  };

  const navClass = ({ isActive }: { isActive: boolean }) =>
    `rounded-lg px-2.5 py-1.5 text-sm font-medium ${
      isActive
        ? 'bg-kumo-tint text-kumo-default'
        : 'text-kumo-subtle hover:bg-kumo-tint hover:text-kumo-default'
    }`;

  return (
    <div className="bg-kumo-canvas text-kumo-default min-h-screen">
      <header className="border-kumo-line bg-kumo-base sticky top-0 z-20 border-b">
        <div className="mx-auto flex max-w-7xl items-center justify-between gap-4 px-4 py-2.5 sm:px-6">
          <div className="flex items-center gap-5">
            <Link
              to="/"
              className="text-kumo-default flex items-center gap-2 text-base font-semibold"
            >
              <span className="bg-kumo-brand flex h-7 w-7 items-center justify-center rounded-lg text-sm font-semibold text-white">
                B
              </span>
              <span>BidFlow</span>
            </Link>

            <nav className="hidden items-center gap-1 md:flex">
              <NavLink to="/" end className={navClass}>
                市场
              </NavLink>
              <NavLink to="/auctions/new" className={navClass}>
                发布拍品
              </NavLink>
              <NavLink to="/wallet" className={navClass}>
                我的资产
              </NavLink>
            </nav>
          </div>

          {/* 顶部全局搜索框（Polymarket 风格居中嵌入导航栏） */}
          <form onSubmit={handleSearch} className="hidden max-w-md flex-1 sm:block">
            <div className="bg-kumo-recessed ring-kumo-line focus-within:ring-kumo-focus flex items-center gap-2 rounded-lg px-3 py-1.5 ring-1">
              <MagnifyingGlassIcon size={15} className="text-kumo-subtle shrink-0" />
              <input
                type="text"
                value={searchText}
                onChange={(e) => setSearchText(e.target.value)}
                placeholder="搜索拍品、藏品或关键字…"
                className="text-kumo-default placeholder:text-kumo-subtle w-full bg-transparent text-sm focus:outline-none"
              />
              {searchText && (
                <button
                  type="button"
                  onClick={handleClearSearch}
                  aria-label="清空搜索"
                  className="text-kumo-subtle hover:text-kumo-default cursor-pointer"
                >
                  <XIcon size={14} />
                </button>
              )}
            </div>
          </form>

          <div className="flex items-center gap-2.5">
            {loading ? null : user ? (
              <>
                <Link
                  to="/wallet"
                  className="bg-kumo-recessed ring-kumo-line hover:bg-kumo-tint hidden items-center gap-2 rounded-lg px-3 py-1.5 ring-1 lg:flex"
                >
                  <span className="text-kumo-subtle text-xs">可用余额</span>
                  <span className="text-kumo-default font-mono text-[0.9em] font-semibold tabular-nums">
                    {formatCents(user.available_balance)}
                  </span>
                </Link>

                <Link
                  to="/profile"
                  className="text-kumo-default hover:bg-kumo-tint flex items-center gap-2 rounded-lg px-2 py-1 text-sm"
                >
                  <UserAvatar
                    publicId={user.public_id}
                    nickname={user.nickname}
                    avatarUrl={user.avatar_url}
                    size={28}
                  />
                  <span className="hidden max-w-24 truncate font-medium sm:inline">
                    {user.nickname}
                  </span>
                </Link>

                <Button
                  size="sm"
                  variant="ghost"
                  onClick={handleLogout}
                  aria-label="退出登录"
                  icon={<SignOutIcon size={15} />}
                />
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

      <main className="mx-auto grid max-w-7xl gap-6 px-4 py-6 sm:px-6">
        {sessionDegraded && (
          <Banner
            variant="alert"
            title="当前为访客浏览模式"
            description="账号服务暂时繁忙，你仍可正常浏览拍品与实时行情，稍后再尝试登录或出价。"
          />
        )}
        <Outlet />
      </main>
    </div>
  );
}
