/**
 * Main Layout Component
 * Application layout with header, main content area, and compact footer.
 */

import { Trans, useTranslation } from 'react-i18next';
import { Outlet, Link } from 'react-router';
import { Package, ExternalLink } from 'lucide-react';

import { LanguageMenu } from '@/components/common/LanguageMenu';
import { Toaster } from '@/components/ui/sonner';
import { UserMenu } from './UserMenu';

// __APP_VERSION__ is injected by vite.config.ts at build time.
const APP_VERSION = __APP_VERSION__;

interface MainLayoutProps {
  title?: string;
}

/**
 * Main Layout Component
 */
export function MainLayout({ title = 'Dockery' }: MainLayoutProps = {}) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col min-h-screen bg-background">
      {/* Header */}
      <header className="bg-background text-foreground">
        <div className="container mx-auto px-4 py-4">
          <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
            {/* Logo and Title */}
            <Link to="/" className="flex items-center gap-3 hover:opacity-80 transition-opacity">
              <Package className="h-8 w-8" />
              <h1 className="text-xl font-bold">{title}</h1>
            </Link>

            {/* Navigation Actions */}
            <div className="ml-auto flex min-w-0 max-w-full items-center gap-2 sm:gap-4">
              <LanguageMenu />
              <UserMenu />
            </div>
          </div>
        </div>
      </header>

      {/* Main Content */}
      <main className="flex-1 container mx-auto px-4 py-6">
        <Outlet />
      </main>

      {/* Compact footer — single row on md+, wraps on narrow screens */}
      <footer className="bg-background text-foreground border-t border-border">
        <div className="container mx-auto px-4 py-2.5 flex flex-wrap items-center justify-between gap-x-4 gap-y-1 text-xs">
          <div className="flex items-center gap-2">
            <span className="text-muted-foreground">{title}</span>
            <span className="font-mono">v{APP_VERSION}</span>
            <span className="text-muted-foreground">·</span>
            <span className="text-muted-foreground">
              <Trans
                i18nKey="footer.author"
                components={{
                  author: (
                    <a
                      href="https://github.com/hstarorg"
                      target="_blank"
                      rel="noopener noreferrer"
                      className="hover:text-foreground transition-colors"
                    />
                  ),
                }}
              />
            </span>
          </div>
          <div className="flex items-center gap-4 text-muted-foreground">
            <a
              href="https://github.com/bizjs/Dockery"
              target="_blank"
              rel="noopener noreferrer"
              className="flex items-center gap-1 hover:text-foreground transition-colors"
            >
              <span>GitHub</span>
              <ExternalLink className="h-3 w-3" />
            </a>
            <a
              href="https://github.com/bizjs/Dockery/blob/main/docs/deployment.md"
              target="_blank"
              rel="noopener noreferrer"
              className="flex items-center gap-1 hover:text-foreground transition-colors"
            >
              <span>{t('footer.docs')}</span>
              <ExternalLink className="h-3 w-3" />
            </a>
          </div>
        </div>
      </footer>
      <Toaster containerAriaLabel={t('common.notifications')} />
    </div>
  );
}
