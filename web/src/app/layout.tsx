import { Link, Outlet } from 'react-router';
import { Text } from '@cloudflare/kumo';

export function RootLayout() {
  return (
    <div className="bg-kumo-canvas text-kumo-default min-h-screen">
      <header className="border-kumo-line bg-kumo-base sticky top-0 z-10 border-b">
        <div className="mx-auto flex max-w-6xl items-center justify-between px-6 py-3">
          <Link to="/" className="text-kumo-default text-base font-semibold">
            BidFlow
          </Link>
          <nav className="text-kumo-subtle flex items-center gap-4 text-sm">
            <Link
              to="/"
              className="hover:bg-kumo-tint hover:text-kumo-default rounded-md px-2.5 py-1.5"
            >
              Auctions
            </Link>
            <Text size="sm" variant="secondary">
              Workspace initialized
            </Text>
          </nav>
        </div>
      </header>
      <main className="mx-auto max-w-6xl px-6 py-8">
        <Outlet />
      </main>
    </div>
  );
}
