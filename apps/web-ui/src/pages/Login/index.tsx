import type React from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Globe, Package } from 'lucide-react';

import { useViewModel } from 'bizify';
import { LoginViewModel } from './view-model';
import { LanguageMenuItems } from '@/components/common/LanguageMenuItems';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import './background.css';

const patternTiles = Array.from({ length: 48 }, (_, index) => index);

export default function LoginPage() {
  const { t } = useTranslation();
  const vm = useViewModel(LoginViewModel);
  const state = vm.useSnapshot();
  const navigate = useNavigate();
  const location = useLocation();

  const from = (location.state as { from?: string } | null)?.from ?? '/';

  async function onSubmit(e: React.SubmitEvent) {
    e.preventDefault();
    const ok = await vm.submit();
    if (ok) {
      navigate(from, { replace: true });
    }
  }

  return (
    <div className="login-page grid min-h-dvh grid-rows-[1fr_auto_1fr] bg-background px-4 sm:px-6">
      <div aria-hidden="true" className="login-decoration">
        {patternTiles.map((tile) => <span key={tile} className="login-pattern" />)}
      </div>

      <header className="flex items-start justify-end pt-4 sm:pt-6">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button type="button" variant="ghost" className="h-11 px-3">
              <Globe aria-hidden="true" />
              {t('language')}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <LanguageMenuItems />
          </DropdownMenuContent>
        </DropdownMenu>
      </header>

      <main className="mx-auto w-full max-w-sm space-y-6 py-6">
        <div className="flex flex-col items-center gap-3">
          <Package className="h-10 w-10" />
          <div className="text-center">
            <h1 className="text-2xl font-bold">Dockery</h1>
            <p className="text-sm text-muted-foreground">{t('login.description')}</p>
          </div>
        </div>

        <form onSubmit={onSubmit} noValidate className="space-y-4 rounded-lg border bg-card p-6 shadow-sm">
          <div className="space-y-2">
            <Label htmlFor="username">{t('login.username')}</Label>
            <Input
              id="username"
              autoComplete="username"
              value={state.username}
              onChange={(e) => vm.setUsername(e.target.value)}
              disabled={state.submitting}
              required
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="password">{t('login.password')}</Label>
            <Input
              id="password"
              type="password"
              autoComplete="current-password"
              value={state.password}
              onChange={(e) => vm.setPassword(e.target.value)}
              disabled={state.submitting}
              required
            />
          </div>
          {state.error && (
            <p className="text-sm text-destructive" role="alert">
              {t(`login.error.${state.error}`)}
            </p>
          )}
          <Button type="submit" className="w-full" disabled={state.submitting}>
            {t(state.submitting ? 'login.submitting' : 'login.submit')}
          </Button>
        </form>
      </main>
    </div>
  );
}
