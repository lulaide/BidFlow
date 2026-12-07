import { createBrowserRouter } from 'react-router';
import { RootLayout } from '@/app/layout';
import { HomePage } from '@/features/auctions/pages/HomePage';

export const router = createBrowserRouter([
  {
    path: '/',
    Component: RootLayout,
    children: [
      {
        index: true,
        Component: HomePage,
      },
    ],
  },
]);
