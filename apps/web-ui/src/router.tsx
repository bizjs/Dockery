import { Trans } from 'react-i18next';
import { createBrowserRouter, Navigate, Outlet, type RouterNavigateOptions, type To } from 'react-router';

import { MainLayout } from '@/layouts/main';
import { AuthGuard } from '@/components/common/AuthGuard';
import { ErrorPage } from '@/components/common/ErrorPage';

import LoginPage from '@/pages/Login';

export const router = createBrowserRouter([
  {
    path: '/login',
    element: <LoginPage />,
  },
  {
    path: '/',
    element: (
      <AuthGuard>
        <MainLayout />
      </AuthGuard>
    ),
    errorElement: <ErrorPage />,
    hydrateFallbackElement: (
      <div className="flex min-h-screen items-center justify-center">
        <p role="status" className="text-sm text-muted-foreground">
          <Trans i18nKey="common.loading" />
        </p>
      </div>
    ),
    children: [
      {
        index: true,
        lazy: { Component: async () => (await import('@/pages/Catalog')).default },
      },
      {
        path: 'tag-list/:image',
        lazy: { Component: async () => (await import('@/pages/TagList')).default },
      },
      {
        element: (
          <AuthGuard adminOnly>
            <Outlet />
          </AuthGuard>
        ),
        children: [
          {
            path: 'admin/users',
            lazy: { Component: async () => (await import('@/pages/Admin/Users')).default },
          },
          {
            path: 'admin/settings',
            lazy: { Component: async () => (await import('@/pages/Admin/Settings')).default },
          },
          {
            path: 'admin/maintenance',
            lazy: { Component: async () => (await import('@/pages/Admin/Maintenance')).default },
          },
          {
            path: 'admin/audit',
            lazy: { Component: async () => (await import('@/pages/Admin/Audit')).default },
          },
        ],
      },
      { path: '*', element: <Navigate to="/" replace /> },
    ],
  },
]);

export function navigate(to: To | null, opts?: RouterNavigateOptions) {
  router.navigate(to, opts);
}
