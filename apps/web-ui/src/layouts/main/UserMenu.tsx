import { useState } from 'react';
import { useNavigate, Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { LogOut, User as UserIcon, Users as UsersIcon, Key, Wrench, ScrollText, Settings } from 'lucide-react';

import { currentUserViewModel } from '@/hooks/use-current-user';
import { LanguageMenuItems } from '@/components/common/LanguageMenuItems';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { userService } from '@/services/user.service';
import { ApiError } from '@/services/api';

/** Header-embedded user menu: shows current user, admin links, self-service
 *  password change, and logout. */
export function UserMenu() {
  const { t } = useTranslation();
  const s = currentUserViewModel.useSnapshot();
  const navigate = useNavigate();

  const [pwOpen, setPwOpen] = useState(false);
  const [oldPw, setOldPw] = useState('');
  const [newPw, setNewPw] = useState('');
  const [pwError, setPwError] = useState<'tooShort' | 'currentRequired' | 'currentIncorrect' | 'failed' | null>(null);
  const [pwSubmitting, setPwSubmitting] = useState(false);
  const [pwSuccess, setPwSuccess] = useState(false);

  if (!s.user) {
    return null;
  }
  // Capture locally so TypeScript narrows inside async handlers below.
  const user = s.user;

  async function doLogout() {
    await currentUserViewModel.logout();
    navigate('/login', { replace: true });
  }

  function openPwDialog() {
    setOldPw('');
    setNewPw('');
    setPwError(null);
    setPwSuccess(false);
    setPwOpen(true);
  }

  async function submitPwChange(e: React.SubmitEvent<HTMLFormElement>) {
    e.preventDefault();
    if (newPw.length < 8) {
      setPwError('tooShort');
      return;
    }
    if (!oldPw) {
      setPwError('currentRequired');
      return;
    }
    setPwSubmitting(true);
    setPwError(null);
    try {
      await userService.setPassword(user.id, { old_password: oldPw, new_password: newPw });
      setPwSuccess(true);
      // Clear form but keep the dialog open briefly so the user sees the success state.
      setOldPw('');
      setNewPw('');
      setTimeout(() => setPwOpen(false), 800);
    } catch (err) {
      setPwError(err instanceof ApiError && err.code === 40102 ? 'currentIncorrect' : 'failed');
    } finally {
      setPwSubmitting(false);
    }
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className="gap-2">
            <UserIcon className="h-4 w-4" />
            <span>{user.username}</span>
            <span className="text-xs text-header-accent-text">({t(`userMenu.roles.${user.role}`)})</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-52">
          <DropdownMenuLabel>{t('userMenu.signedInAs', { username: user.username })}</DropdownMenuLabel>
          <DropdownMenuSeparator />
          {currentUserViewModel.isAdmin && (
            <>
              <DropdownMenuItem asChild>
                <Link to="/admin/users" className="cursor-pointer">
                  <UsersIcon className="h-4 w-4 mr-2" />
                  {t('userMenu.manageUsers')}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem asChild>
                <Link to="/admin/settings" className="cursor-pointer">
                  <Settings className="h-4 w-4 mr-2" />
                  {t('userMenu.settings')}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem asChild>
                <Link to="/admin/maintenance" className="cursor-pointer">
                  <Wrench className="h-4 w-4 mr-2" />
                  {t('userMenu.maintenance')}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem asChild>
                <Link to="/admin/audit" className="cursor-pointer">
                  <ScrollText className="h-4 w-4 mr-2" />
                  {t('userMenu.auditLog')}
                </Link>
              </DropdownMenuItem>
            </>
          )}
          <DropdownMenuItem onSelect={openPwDialog}>
            <Key className="h-4 w-4 mr-2" />
            {t('userMenu.password.title')}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">{t('language')}</DropdownMenuLabel>
          <LanguageMenuItems />
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={doLogout}>
            <LogOut className="h-4 w-4 mr-2" />
            {t('userMenu.signOut')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Dialog open={pwOpen} onOpenChange={setPwOpen}>
        <DialogContent closeLabel={t('userMenu.password.close')}>
          <form onSubmit={submitPwChange} noValidate>
            <DialogHeader>
              <DialogTitle>{t('userMenu.password.title')}</DialogTitle>
              <DialogDescription>
                {t('userMenu.password.description')}
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-4 py-4">
              <div className="space-y-2">
                <Label htmlFor="self-old-password">{t('userMenu.password.current')}</Label>
                <Input
                  id="self-old-password"
                  type="password"
                  autoComplete="current-password"
                  value={oldPw}
                  onChange={(e) => setOldPw(e.target.value)}
                  disabled={pwSubmitting}
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="self-new-password">{t('userMenu.password.new')}</Label>
                <Input
                  id="self-new-password"
                  type="password"
                  autoComplete="new-password"
                  value={newPw}
                  onChange={(e) => setNewPw(e.target.value)}
                  disabled={pwSubmitting}
                  minLength={8}
                  required
                />
              </div>
              {pwError && <p role="alert" className="text-sm text-destructive">{t(`userMenu.password.error.${pwError}`)}</p>}
              {pwSuccess && <p className="text-sm text-emerald-600">{t('userMenu.password.updated')}</p>}
            </div>
            <DialogFooter>
              <Button
                type="button"
                variant="ghost"
                onClick={() => setPwOpen(false)}
                disabled={pwSubmitting}
              >
                {t('userMenu.password.cancel')}
              </Button>
              <Button type="submit" disabled={pwSubmitting}>
                {t(pwSubmitting ? 'userMenu.password.saving' : 'userMenu.password.title')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  );
}
