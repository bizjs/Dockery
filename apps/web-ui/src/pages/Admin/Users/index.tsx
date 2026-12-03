import { Trans, useTranslation } from 'react-i18next';
import type React from 'react';
import { Trash2, Plus, Key, Shield, X } from 'lucide-react';

import { useViewModel } from 'bizify';
import { UsersViewModel } from './view-model';
import { currentUserViewModel } from '@/hooks/use-current-user';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { LocalizedDialogContent, LocalizedSheetContent } from '@/components/common/LocalizedDialogContent';
import {
  Dialog,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Sheet,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import type { UserRole } from '@/services/auth.service';

export default function UsersPage() {
  const { t, i18n } = useTranslation();
  const vm = useViewModel(UsersViewModel);
  const s = vm.useSnapshot();
  const me = currentUserViewModel.useSnapshot().user;
  const usersLoaded = !s.loading && s.error !== 'users.error.load';

  async function onCreateSubmit(e: React.SubmitEvent) {
    e.preventDefault();
    await vm.submitCreate();
  }

  async function onResetPwSubmit(e: React.SubmitEvent) {
    e.preventDefault();
    await vm.submitResetPassword();
  }

  async function onAddPatternsSubmit(e: React.SubmitEvent) {
    e.preventDefault();
    await vm.submitAddPatterns();
  }

  async function onEditPatternSubmit(e: React.SubmitEvent) {
    e.preventDefault();
    await vm.submitEditPattern();
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold">{t('users.title')}</h2>
          {usersLoaded && (
            <p className="text-sm text-muted-foreground mt-1">
              {t('users.count', { count: s.users.length })}
            </p>
          )}
        </div>
        <Button onClick={() => vm.openCreate()}>
          <Plus className="h-4 w-4 mr-2" />
          {t('users.createTitle')}
        </Button>
      </div>

      {s.error && (
        <div className="rounded-md border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive">
          {t(s.error)}
        </div>
      )}

      <div className="rounded-md border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-16">ID</TableHead>
              <TableHead>{t('login.username')}</TableHead>
              <TableHead className="w-32">{t('users.role')}</TableHead>
              <TableHead className="w-32">{t('users.status')}</TableHead>
              <TableHead className="w-48">{t('common.created')}</TableHead>
              <TableHead className="w-48 text-right">{t('common.actions')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {s.loading && (
              <TableRow>
                <TableCell colSpan={6} className="text-center py-8 text-muted-foreground">
                  {t('common.loading')}
                </TableCell>
              </TableRow>
            )}
            {usersLoaded && s.users.length === 0 && (
              <TableRow>
                <TableCell colSpan={6} className="text-center py-8 text-muted-foreground">
                  {t('users.empty')}
                </TableCell>
              </TableRow>
            )}
            {s.users.map((u) => {
              const isSelf = me?.id === u.id;
              return (
                <TableRow key={u.id}>
                  <TableCell className="font-mono text-xs">{u.id}</TableCell>
                  <TableCell className="font-medium">
                    {u.username}
                    {isSelf && (
                      <span className="ml-2 text-xs text-muted-foreground">{t('users.you')}</span>
                    )}
                  </TableCell>
                  <TableCell>
                    <Select
                      value={u.role}
                      onValueChange={(v) => vm.setRole(u, v as UserRole)}
                      disabled={isSelf}
                    >
                      <SelectTrigger className="h-8 w-28 text-xs" aria-label={t('users.role')}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent position="popper">
                        <SelectItem value="admin">{t('userMenu.roles.admin')}</SelectItem>
                        <SelectItem value="write">{t('userMenu.roles.write')}</SelectItem>
                        <SelectItem value="view">{t('userMenu.roles.view')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </TableCell>
                  <TableCell>
                    <label className="inline-flex items-center gap-2 text-xs">
                      <Switch
                        checked={!u.disabled}
                        onCheckedChange={() => vm.toggleDisabled(u)}
                        disabled={isSelf}
                      />
                      <span>{t(u.disabled ? 'users.disabled' : 'users.active')}</span>
                    </label>
                  </TableCell>
                  <TableCell className="text-xs text-muted-foreground">
                    {new Date(u.created_at * 1000).toLocaleString(i18n.resolvedLanguage)}
                  </TableCell>
                  <TableCell className="text-right">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => vm.openPermissions(u)}
                        disabled={u.role === 'admin'}
                        title={t(u.role === 'admin' ? 'users.adminAccess' : 'users.managePermissions')}
                      >
                        <Shield className="h-4 w-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => vm.askResetPassword(u)}
                        title={t('users.resetPassword')}
                      >
                        <Key className="h-4 w-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => vm.askDelete(u)}
                        disabled={isSelf}
                        title={t(isSelf ? 'users.cannotDeleteSelf' : 'users.deleteUser')}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>

      {/* Create dialog */}
      <Dialog open={s.createOpen} onOpenChange={(open) => (open ? vm.openCreate() : vm.closeCreate())}>
        <LocalizedDialogContent closeLabel={t('common.close')}>
          <form onSubmit={onCreateSubmit} noValidate>
            <DialogHeader>
              <DialogTitle>{t('users.createTitle')}</DialogTitle>
              <DialogDescription>
                <Trans
                  i18nKey="users.createDescription"
                  values={{
                    admin: t('userMenu.roles.admin'),
                    write: t('userMenu.roles.write'),
                    view: t('userMenu.roles.view'),
                  }}
                />
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-4 py-4">
              <div className="space-y-2">
                <Label htmlFor="new-username">{t('login.username')}</Label>
                <Input
                  id="new-username"
                  value={s.createForm.username}
                  onChange={(e) => vm.setCreateField('username', e.target.value)}
                  disabled={s.createSubmitting}
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="new-password">{t('login.password')}</Label>
                <Input
                  id="new-password"
                  type="password"
                  value={s.createForm.password}
                  onChange={(e) => vm.setCreateField('password', e.target.value)}
                  disabled={s.createSubmitting}
                  minLength={8}
                  required
                />
                <p className="text-xs text-muted-foreground">{t('users.passwordHint')}</p>
              </div>
              <div className="space-y-2">
                <Label htmlFor="new-role">{t('users.role')}</Label>
                <Select
                  value={s.createForm.role}
                  onValueChange={(v) => vm.setCreateField('role', v as typeof s.createForm.role)}
                  disabled={s.createSubmitting}
                >
                  <SelectTrigger id="new-role" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent position="popper">
                    <SelectItem value="admin">{t('userMenu.roles.admin')}</SelectItem>
                    <SelectItem value="write">{t('userMenu.roles.write')}</SelectItem>
                    <SelectItem value="view">{t('userMenu.roles.view')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              {s.createError && <p role="alert" className="text-sm text-destructive">{t(s.createError)}</p>}
            </div>
            <DialogFooter>
              <Button type="button" variant="ghost" onClick={() => vm.closeCreate()} disabled={s.createSubmitting}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={s.createSubmitting}>
                {s.createSubmitting ? t('users.creating') : t('users.create')}
              </Button>
            </DialogFooter>
          </form>
        </LocalizedDialogContent>
      </Dialog>

      {/* Reset password dialog */}
      <Dialog
        open={!!s.pwTarget}
        onOpenChange={(open) => !open && vm.cancelResetPassword()}
      >
        <LocalizedDialogContent closeLabel={t('common.close')}>
          <form onSubmit={onResetPwSubmit} noValidate>
            <DialogHeader>
              <DialogTitle>{t('users.resetPassword')}</DialogTitle>
              <DialogDescription>
                {t('users.resetDescription', { username: s.pwTarget?.username })}
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-4 py-4">
              <div className="space-y-2">
                <Label htmlFor="reset-new-password">{t('userMenu.password.new')}</Label>
                <Input
                  id="reset-new-password"
                  type="password"
                  value={s.pwForm.newPassword}
                  onChange={(e) => vm.setPwField('newPassword', e.target.value)}
                  disabled={s.pwSubmitting}
                  minLength={8}
                  required
                />
                <p className="text-xs text-muted-foreground">{t('users.passwordHint')}</p>
              </div>
              {s.pwError && <p role="alert" className="text-sm text-destructive">{t(s.pwError)}</p>}
            </div>
            <DialogFooter>
              <Button
                type="button"
                variant="ghost"
                onClick={() => vm.cancelResetPassword()}
                disabled={s.pwSubmitting}
              >
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={s.pwSubmitting}>
                {s.pwSubmitting ? t('common.saving') : t('users.resetPassword')}
              </Button>
            </DialogFooter>
          </form>
        </LocalizedDialogContent>
      </Dialog>

      {/* Permissions drawer (sheet) */}
      <Sheet open={!!s.permsTarget} onOpenChange={(open) => !open && vm.closePermissions()}>
        <LocalizedSheetContent side="right" closeLabel={t('common.close')} className="w-full gap-0 overflow-y-auto p-6 sm:max-w-lg">
          <SheetHeader className="p-0 pr-6">
            <SheetTitle>
              {t('users.permissions.title', { username: s.permsTarget?.username })}
            </SheetTitle>
            <SheetDescription>
              {s.permsTarget && t('users.permissions.description', {
                role: t(`userMenu.roles.${s.permsTarget.role}`),
              })}
            </SheetDescription>
          </SheetHeader>

          <div className="space-y-4 py-4">
            {s.permsError && (
              <div className="rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive">
                {t(s.permsError)}
              </div>
            )}

            {/* Add patterns */}
            <form onSubmit={onAddPatternsSubmit} className="space-y-2">
              <Label htmlFor="perms-add">{t('users.permissions.addLabel')}</Label>
              <Input
                id="perms-add"
                placeholder="alice/*  shared/app  team/api/*"
                value={s.permsAddText}
                onChange={(e) => vm.setPermsAddText(e.target.value)}
                disabled={s.permsAddSubmitting}
              />
              <div className="flex items-center justify-between">
                <p className="text-xs text-muted-foreground">
                  <Trans i18nKey="users.permissions.help" components={{ code: <code /> }} />
                </p>
                <Button type="submit" size="sm" disabled={s.permsAddSubmitting}>
                  {s.permsAddSubmitting ? t('users.permissions.adding') : t('users.permissions.add')}
                </Button>
              </div>
            </form>

            {/* List */}
            <div className="rounded-md border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('users.permissions.pattern')}</TableHead>
                    <TableHead className="w-40">{t('users.permissions.added')}</TableHead>
                    <TableHead className="w-20 text-right"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {s.permsLoading && (
                    <TableRow>
                      <TableCell colSpan={3} className="text-center py-6 text-muted-foreground">
                        {t('common.loading')}
                      </TableCell>
                    </TableRow>
                  )}
                  {!s.permsLoading && s.permsError !== 'users.error.permissionsLoad' && s.perms.length === 0 && (
                    <TableRow>
                      <TableCell colSpan={3} className="text-center py-6 text-muted-foreground">
                        {t('users.permissions.empty')}
                      </TableCell>
                    </TableRow>
                  )}
                  {s.perms.map((p) => {
                    const isEditing = s.permsEditingId === p.id;
                    const busy = s.permsRowBusyId === p.id;
                    return (
                      <TableRow key={p.id}>
                        <TableCell>
                          {isEditing ? (
                            <form onSubmit={onEditPatternSubmit} className="flex items-center gap-1">
                              <Input
                                value={s.permsEditText}
                                aria-label={t('users.permissions.pattern')}
                                onChange={(e) => vm.setPermsEditText(e.target.value)}
                                className="h-8 font-mono text-xs"
                                autoFocus
                                disabled={busy}
                              />
                              <Button type="submit" size="sm" variant="outline" disabled={busy}>
                                {t('common.save')}
                              </Button>
                              <Button
                                type="button"
                                size="sm"
                                variant="ghost"
                                onClick={() => vm.cancelEditPattern()}
                                aria-label={t('common.cancel')}
                                disabled={busy}
                              >
                                <X className="h-4 w-4" />
                              </Button>
                            </form>
                          ) : (
                            <button
                              type="button"
                              onClick={() => vm.startEditPattern(p)}
                              className="font-mono text-xs text-left hover:underline"
                            >
                              {p.repo_pattern}
                            </button>
                          )}
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          {new Date(p.created_at * 1000).toLocaleString(i18n.resolvedLanguage)}
                        </TableCell>
                        <TableCell className="text-right">
                          {!isEditing && (
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => vm.revokePermission(p)}
                              aria-label={t('users.permissions.revoke', { pattern: p.repo_pattern })}
                              disabled={busy}
                            >
                              <Trash2 className="h-4 w-4" />
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          </div>
        </LocalizedSheetContent>
      </Sheet>

      {/* Delete confirmation */}
      <AlertDialog open={!!s.deleteTarget} onOpenChange={(open) => !open && vm.cancelDelete()}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('users.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('users.deleteDescription', { username: s.deleteTarget?.username })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={s.deleteSubmitting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => vm.confirmDelete()} disabled={s.deleteSubmitting}>
              {t(s.deleteSubmitting ? 'common.deleting' : 'common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
