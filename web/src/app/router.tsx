import { createBrowserRouter, Link } from 'react-router';
import { Button, LayerCard, Text } from '@cloudflare/kumo';
import { RootLayout } from '@/app/layout';
import { AuctionDetailPage } from '@/features/auctions/pages/AuctionDetailPage';
import { CreateAuctionPage } from '@/features/auctions/pages/CreateAuctionPage';
import { HomePage } from '@/features/auctions/pages/HomePage';
import { LoginPage } from '@/features/auth/pages/LoginPage';
import { RegisterPage } from '@/features/auth/pages/RegisterPage';
import { ProfilePage } from '@/features/profile/pages/ProfilePage';
import { WalletPage } from '@/features/wallet/pages/WalletPage';

function RouteErrorBoundary() {
  return (
    <div className="mx-auto max-w-md pt-12">
      <LayerCard className="ring-kumo-line px-6 py-5 shadow-sm ring">
        <div className="grid gap-4">
          <Text as="h1" variant="heading3">
            页面加载异常
          </Text>
          <Text variant="secondary">请求的地址不存在或服务暂时不可用。</Text>
          <Link to="/">
            <Button variant="primary">返回大厅</Button>
          </Link>
        </div>
      </LayerCard>
    </div>
  );
}

export const router = createBrowserRouter([
  {
    path: '/',
    Component: RootLayout,
    ErrorBoundary: RouteErrorBoundary,
    children: [
      { index: true, Component: HomePage },
      { path: 'login', Component: LoginPage },
      { path: 'register', Component: RegisterPage },
      { path: 'auctions/new', Component: CreateAuctionPage },
      { path: 'auctions/:id', Component: AuctionDetailPage },
      { path: 'wallet', Component: WalletPage },
      { path: 'profile', Component: ProfilePage },
    ],
  },
]);
