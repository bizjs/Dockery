import { expect, test } from '@playwright/test';
import { signIn } from './session.mjs';

const adminPassword = process.env.DOCKERY_TEST_ADMIN_PASSWORD;
const userPassword = process.env.DOCKERY_TEST_USER_PASSWORD;
const repo = process.env.DOCKERY_TEST_REPOSITORY;
const multiArchRepo = process.env.DOCKERY_TEST_MULTIARCH_REPOSITORY;

test('an administrator can grant access and a reader can manage their session and password', async ({ page, browser }) => {
  await signIn(page, 'admin', adminPassword);
  await page.goto('/admin/users');
  await page.getByRole('button', { name: 'Create user' }).click();
  const create = page.getByRole('dialog', { name: 'Create user' });
  await create.getByLabel('Username').fill('browser-reader');
  await create.getByLabel('Password').fill(userPassword);
  await create.getByRole('combobox').click();
  await page.getByRole('option', { name: 'Read-only' }).click();
  await create.getByRole('button', { name: 'Create', exact: true }).click();
  const readerRow = page.getByRole('row').filter({ hasText: 'browser-reader' });
  await readerRow.getByTitle('Manage repository permissions').click();
  const permissions = page.getByRole('dialog', { name: 'Repository permissions for browser-reader' });
  await permissions.getByLabel('Add patterns').fill(repo);
  await permissions.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(permissions.getByText(repo, { exact: true })).toBeVisible();

  const context = await browser.newContext({ baseURL: process.env.DOCKERY_E2E_URL, locale: 'en-US' });
  try {
    const reader = await context.newPage();
    await signIn(reader, 'browser-reader', userPassword);
    await expect(reader.getByRole('link', { name: repo })).toBeVisible();
    await expect(reader.getByRole('link', { name: multiArchRepo })).toHaveCount(0);
    // Read-only user can inspect tag details, while delete buttons and selection checkboxes are hidden.
    await reader.getByRole('link', { name: repo }).click();
    await expect(reader.getByText('3 tags available')).toBeVisible();
    await expect(reader.getByRole('button', { name: 'Details' }).first()).toBeVisible();
    await expect(reader.getByRole('button', { name: 'Delete', exact: true })).toHaveCount(0);
    await expect(reader.getByRole('checkbox')).toHaveCount(0);
    await reader.goto('/');
    await reader.reload();
    await expect(reader.getByRole('link', { name: repo })).toBeVisible();
    await reader.goto('/admin/users');
    await expect(reader.getByText('Access denied')).toBeVisible();
    expect((await reader.request.get('/api/users')).status()).toBe(403);
    const account = reader.getByRole('button', { name: /browser-reader.*Read-only/ });
    await account.click();
    await reader.getByRole('menuitem', { name: 'Change password' }).click();
    const change = reader.getByRole('dialog', { name: 'Change password' });
    const newPassword = 'dockery-browser-new-password';
    await change.getByLabel('Current password').fill(userPassword);
    await change.getByLabel('New password').fill(newPassword);
    await change.getByRole('button', { name: 'Change password' }).click();
    await expect(change.getByText('Password updated.')).toBeVisible();
    await reader.keyboard.press('Escape');
    await account.click();
    await reader.getByRole('menuitem', { name: 'Sign out' }).click();
    await expect(reader).toHaveURL(/\/login$/);
    expect((await reader.request.get('/api/auth/me')).status()).toBe(401);
    await signIn(reader, 'browser-reader', newPassword);
  } finally {
    await context.close();
  }
  await page.keyboard.press('Escape');
  await readerRow.getByTitle('Delete user').click();
  await page.getByRole('alertdialog', { name: 'Delete user?' }).getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(readerRow).toHaveCount(0);
});

test('viewing tag digests and bulk-deleting shared-digest tags updates the catalog row', async ({ page }) => {
  await signIn(page, 'admin', adminPassword);
  const image = page.getByRole('link', { name: repo });
  const entry = page.getByRole('row').filter({ has: image });
  const search = page.getByRole('textbox', { name: 'Search images…' });
  await search.fill('no-such-image');
  await expect(page.getByText('No images match your search.')).toBeVisible();
  await search.fill('');
  await expect(entry.getByRole('cell', { name: '3', exact: true })).toBeVisible();
  await image.click();
  await expect(page.getByText('3 tags available')).toBeVisible();

  const newest = page.getByRole('row').filter({ has: page.getByRole('cell', { name: '2.0.0', exact: true }) });
  const alias = page.getByRole('row').filter({ has: page.getByRole('cell', { name: '2.0.0-alias', exact: true }) });
  await expect(newest.getByRole('cell', { name: /^sha256:[a-f0-9]{64}$/ })).toBeVisible();
  await expect(alias.getByRole('cell', { name: /^sha256:[a-f0-9]{64}$/ })).toBeVisible();

  await newest.getByRole('button', { name: 'Details' }).click();
  const details = page.getByRole('dialog', { name: `Tag details: ${repo}:2.0.0` });
  await expect(details.getByText('Pull command', { exact: true })).toBeVisible();
  await expect(details.locator('code', { hasText: /^sha256:[a-f0-9]{64}$/ }).first()).toBeVisible();
  await page.keyboard.press('Escape');

  await page.getByRole('checkbox', { name: 'Select tag 2.0.0', exact: true }).click();
  await page.getByRole('checkbox', { name: 'Select tag 2.0.0-alias', exact: true }).click();
  await page.getByRole('button', { name: 'Delete 2 tags', exact: true }).click();
  await page.getByRole('alertdialog', { name: 'Delete 2 tags?' }).getByRole('button', { name: 'Delete 2 tags', exact: true }).click();
  await expect(page.getByText('Deleted 2 tags.')).toBeVisible();
  await expect(page.getByText('1 tag available')).toBeVisible();

  await page.goto('/');
  await expect(entry.getByText('1.0.0', { exact: true })).toBeVisible();
  await expect(entry.getByRole('cell', { name: '1', exact: true })).toBeVisible();
});

test('language selection persists after refresh', async ({ page }) => {
  await page.goto('/login');
  await page.getByRole('button', { name: 'Language' }).click();
  await page.getByRole('menuitemradio', { name: '简体中文' }).click();
  await expect(page.getByRole('button', { name: '登录' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('button', { name: '登录' })).toBeVisible();
});

test('an administrator saves a registry exception and sees a completed GC in the audit log', async ({ page }) => {
  await signIn(page, 'admin', adminPassword);
  await page.goto('/admin/settings');
  await expect(page.getByRole('switch', { name: 'Tag overwrite protection' })).toBeChecked();
  await page.getByLabel('Overwrite exceptions').fill('release-*');
  await page.getByRole('button', { name: 'Save exceptions' }).click();
  await expect(page.getByText('Invalid tag name: release-*')).toBeVisible();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await page.getByLabel('Overwrite exceptions').fill('nightly, latest, latest');
  await page.getByRole('button', { name: 'Save exceptions' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Save exceptions' }).click();
  await expect(page.getByText('Overwrite exceptions updated.')).toBeVisible();
  await page.reload();
  await expect(page.getByLabel('Overwrite exceptions')).toHaveValue('latest, nightly');

  await page.goto('/admin/maintenance');
  await page.getByRole('button', { name: 'Run garbage collection' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Run garbage collection' }).click();
  await expect(page.getByText(/^Completed in/)).toBeVisible({ timeout: 30_000 });
  await page.goto('/admin/audit');
  await expect(page.getByRole('row').filter({ hasText: 'Garbage collection finished' })).toBeVisible();
});

test('multi-architecture OCI image index renders platform badges and per-platform drawer details', async ({ page }) => {
  await signIn(page, 'admin', adminPassword);
  const imageLink = page.getByRole('link', { name: multiArchRepo });
  const catalogRow = page.getByRole('row').filter({ has: imageLink });
  await expect(catalogRow).toContainText('linux/amd64');
  await expect(catalogRow).toContainText('linux/arm64');

  await imageLink.click();
  await expect(page.getByText('1 tag available')).toBeVisible();
  const tagRow = page.getByRole('row').filter({ has: page.getByRole('cell', { name: 'v1.0.0', exact: true }) });
  await expect(tagRow).toContainText('linux/amd64, linux/arm64');
  await expect(tagRow).toContainText('313.00B');

  await tagRow.getByRole('button', { name: 'Details' }).click();
  const drawer = page.getByRole('dialog', { name: `Tag details: ${multiArchRepo}:v1.0.0` });
  await expect(drawer.getByText('Platforms (2)')).toBeVisible();
  await expect(drawer.getByText('Total size (all platforms)')).toBeVisible();
  await expect(drawer.getByText('linux/amd64')).toBeVisible();
  await expect(drawer.getByText('linux/arm64')).toBeVisible();
});

test('user role/status/password/permission management, mid-session 401 redirect, and audit filtering/expansion work end-to-end', async ({ page, browser }) => {
  await signIn(page, 'admin', adminPassword);
  await page.goto('/admin/users');

  // Create user `lifecycle-user` with Read-only role.
  await page.getByRole('button', { name: 'Create user' }).click();
  const create = page.getByRole('dialog', { name: 'Create user' });
  await create.getByLabel('Username').fill('lifecycle-user');
  await create.getByLabel('Password').fill(userPassword);
  await create.getByRole('combobox').click();
  await page.getByRole('option', { name: 'Read-only' }).click();
  await create.getByRole('button', { name: 'Create', exact: true }).click();

  const userRow = page.getByRole('row').filter({ hasText: 'lifecycle-user' });
  await expect(userRow).toBeVisible();

  // Add, edit inline, and revoke a repository permission pattern.
  await userRow.getByTitle('Manage repository permissions').click();
  const permsSheet = page.getByRole('dialog', { name: 'Repository permissions for lifecycle-user' });
  await permsSheet.getByLabel('Add patterns').fill('team/alpha');
  await permsSheet.getByRole('button', { name: 'Add', exact: true }).click();
  await permsSheet.getByRole('button', { name: 'team/alpha', exact: true }).click();
  await permsSheet.getByRole('textbox', { name: 'Pattern', exact: true }).fill(repo);
  await permsSheet.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(permsSheet.getByRole('button', { name: repo, exact: true })).toBeVisible();
  await permsSheet.getByRole('button', { name: `Remove pattern ${repo}` }).click();
  await expect(permsSheet.getByText("No patterns. The user's role applies to every repository.")).toBeVisible();
  await page.keyboard.press('Escape');

  // Upgrade role from Read-only -> Read/write; verify delete affordances appear for the user.
  await userRow.getByRole('combobox', { name: 'Role' }).click();
  await page.getByRole('option', { name: 'Read/write' }).click();

  const context = await browser.newContext({ baseURL: process.env.DOCKERY_E2E_URL, locale: 'en-US' });
  try {
    const member = await context.newPage();
    await signIn(member, 'lifecycle-user', userPassword);
    await member.goto(`/?q=${encodeURIComponent(multiArchRepo)}`);
    await expect(member.getByRole('link', { name: multiArchRepo })).toBeVisible();
    await member.getByRole('link', { name: multiArchRepo }).click();
    await expect(member.getByRole('button', { name: 'Delete', exact: true })).toBeVisible();
    await expect(member.getByRole('checkbox', { name: 'Select tag v1.0.0' })).toBeVisible();

    // Disable user as admin while member is mid-session -> next UI API action receives 401 and redirects to /login preserving location.
    await member.goto(`/?q=multiarch`);
    await expect(member.getByRole('link', { name: multiArchRepo })).toBeVisible();
    await userRow.getByRole('switch').click();
    await expect(userRow.getByText('Disabled')).toBeVisible();

    await member.getByRole('button', { name: 'Refresh', exact: true }).click();
    await expect(member).toHaveURL(/\/login$/);

    // Re-enable user and reset password as admin -> logging back in restores `/ ?q=multiarch`.
    await userRow.getByRole('switch').click();
    await expect(userRow.getByText('Active')).toBeVisible();
    const resetPw = 'admin-reset-password-99';
    await userRow.getByTitle('Reset password').click();
    const resetDialog = page.getByRole('dialog', { name: 'Reset password' });
    await resetDialog.getByLabel('New password').fill(resetPw);
    await resetDialog.getByRole('button', { name: 'Reset password' }).click();
    await expect(resetDialog).toHaveCount(0);

    await member.getByLabel('Username').fill('lifecycle-user');
    await member.getByLabel('Password').fill(resetPw);
    await member.getByRole('button', { name: 'Sign in' }).click();
    await expect(member).toHaveURL(/\?q=multiarch$/);
    await expect(member.getByRole('link', { name: multiArchRepo })).toBeVisible();
  } finally {
    await context.close();
  }

  // Clean up test user.
  await userRow.getByTitle('Delete user').click();
  await page.getByRole('alertdialog', { name: 'Delete user?' }).getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(userRow).toHaveCount(0);

  // Audit log: filter by Actor + Action, expand row to inspect JSON detail, and test pagination with limit=25.
  await page.goto('/admin/audit');
  await page.getByLabel('Actor').fill('admin');
  await page.getByRole('combobox', { name: 'Action' }).click();
  await page.getByRole('option', { name: 'User role changed' }).click();
  await page.getByRole('button', { name: 'Apply filters' }).click();
  const roleChangedRow = page.getByRole('row').filter({ hasText: 'user:lifecycle-user' }).first();
  await expect(roleChangedRow).toBeVisible();
  await roleChangedRow.click();
  await expect(page.locator('pre', { hasText: '"to": "write"' })).toBeVisible();

  await page.getByRole('button', { name: 'Clear' }).click();
  await page.getByRole('combobox', { name: 'Rows per page' }).click();
  await page.getByRole('option', { name: '25', exact: true }).click();
  const nextBtn = page.getByRole('button', { name: 'Next page' });
  if (await nextBtn.isEnabled()) {
    await nextBtn.click();
    await expect(page.getByRole('button', { name: 'Previous page' })).toBeEnabled();
  }
});
