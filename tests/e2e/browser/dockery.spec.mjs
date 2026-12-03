import { expect, test } from '@playwright/test';

const adminPassword = process.env.DOCKERY_TEST_ADMIN_PASSWORD;
const userPassword = process.env.DOCKERY_TEST_USER_PASSWORD;
const repo = process.env.DOCKERY_TEST_REPOSITORY;

async function signIn(page, username, password) {
  await page.goto('/');
  await expect(page).toHaveURL(/\/login$/);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Images' })).toBeVisible();
}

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

test('deleting a tag updates its catalog row', async ({ page }) => {
  await signIn(page, 'admin', adminPassword);
  const image = page.getByRole('link', { name: repo });
  const entry = page.getByRole('row').filter({ has: image });
  const search = page.getByRole('textbox', { name: 'Search images…' });
  await search.fill('no-such-image');
  await expect(page.getByText('No images match your search.')).toBeVisible();
  await search.fill('');
  await expect(entry.getByRole('cell', { name: '2', exact: true })).toBeVisible();
  await image.click();
  await expect(page.getByText('2 tags available')).toBeVisible();
  const newest = page.getByRole('row').filter({ has: page.getByRole('cell', { name: '2.0.0', exact: true }) });
  await newest.getByRole('button', { name: 'Details' }).click();
  const details = page.getByRole('dialog', { name: `Tag details: ${repo}:2.0.0` });
  await expect(details.getByText('Pull command', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await newest.getByRole('button', { name: 'Delete', exact: true }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete', exact: true }).click();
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
  await page.getByLabel('Overwrite exceptions').fill('latest');
  await page.getByRole('button', { name: 'Save exceptions' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Save exceptions' }).click();
  await expect(page.getByText('Overwrite exceptions updated.')).toBeVisible();
  await page.reload();
  await expect(page.getByLabel('Overwrite exceptions')).toHaveValue('latest');

  await page.goto('/admin/maintenance');
  await page.getByRole('button', { name: 'Run garbage collection' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Run garbage collection' }).click();
  await expect(page.getByText(/^Completed in/)).toBeVisible({ timeout: 30_000 });
  await page.goto('/admin/audit');
  await expect(page.getByRole('row').filter({ hasText: 'Garbage collection finished' })).toBeVisible();
});
