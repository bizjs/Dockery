import { expect, test } from '@playwright/test';
import { signIn } from './session.mjs';

const ok = (data) => ({ code: 0, message: 'ok', data });

async function catalogFixture(page, total) {
  const requests = [];
  await page.route('**/api/registry/overview?*', async (route) => {
    const query = new URL(route.request().url()).searchParams;
    requests.push(Object.fromEntries(query));
    const pageNumber = Number(query.get('page') ?? 0);
    const pageSize = Number(query.get('page_size') ?? 50);
    const items = pageNumber * pageSize < total
      ? [{ repo: 'fixture/app', latest_tag: 'latest', tag_count: 1, size: 10, refreshed_at: 1 }]
      : [];
    await route.fulfill({ json: ok({ items, total, page: pageNumber, page_size: pageSize }) });
  });
  return requests;
}

test('catalog bookmarks, debounced searches, sort and paging stay in sync', async ({ page }) => {
  const requests = await catalogFixture(page, 130);
  const latestRequest = () => requests.at(-1);
  const search = page.getByRole('textbox', { name: 'Search images…' });
  await signIn(page);
  await page.goto('/?q=initial&sort=name&dir=asc&page=2&size=25');
  await expect(search).toHaveValue('initial');
  await expect.poll(latestRequest).toEqual({ q: 'initial', sort: 'name', direction: 'asc', page: '2', page_size: '25' });
  await expect(page.getByRole('link', { name: 'fixture/app' })).toBeVisible();

  await page.clock.install();
  const beforeSearch = requests.length;
  await search.fill('a');
  await search.fill('al');
  await search.fill('alpha');
  await page.clock.runFor(350);
  await expect.poll(latestRequest).toEqual({ q: 'alpha', sort: 'name', direction: 'asc', page: '0', page_size: '25' });
  expect(requests.slice(beforeSearch).map(({ q }) => q)).toEqual(['alpha']);
  await expect(page).toHaveURL(/q=alpha/);
  await expect(page.getByRole('button', { name: 'First page' })).toBeDisabled();

  await page.getByRole('button', { name: 'Next page' }).click();
  await expect.poll(latestRequest).toMatchObject({ page: '1' });
  const beforeSort = requests.length;
  await search.fill('sorted');
  await page.getByRole('button', { name: 'Image', exact: true }).click();
  await expect.poll(latestRequest).toMatchObject({ page: '0', sort: 'name', direction: 'desc', q: 'sorted' });
  await page.clock.runFor(350);
  expect(requests.slice(beforeSort).map(({ q }) => q)).toEqual(['sorted']);
  await page.getByRole('button', { name: 'Size', exact: true }).click();
  await expect.poll(latestRequest).toMatchObject({ page: '0', sort: 'size', direction: 'desc' });
  await page.getByRole('button', { name: 'Next page' }).click();
  await expect.poll(latestRequest).toMatchObject({ page: '1' });
  await page.getByRole('combobox', { name: 'Rows per page' }).click();
  await page.getByRole('option', { name: '100', exact: true }).click();
  await expect.poll(latestRequest).toMatchObject({ page: '0', page_size: '100' });

  const beforeRefresh = requests.length;
  await search.fill('beta');
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect.poll(latestRequest).toMatchObject({ q: 'beta', page: '0', page_size: '100', sort: 'size', direction: 'desc' });
  await page.clock.runFor(350);
  expect(requests.slice(beforeRefresh).map(({ q }) => q)).toEqual(['beta']);
  await page.reload();
  await expect(search).toHaveValue('beta');
  await expect.poll(latestRequest).toMatchObject({ q: 'beta', page_size: '100', sort: 'size', direction: 'desc' });
});

test('catalog ignores invalid bookmark values and recovers from a deleted last page', async ({ page }) => {
  const requests = await catalogFixture(page, 51);
  await signIn(page);
  await page.goto('/?q=&dir=sideways&sort=unknown&page=-1&size=42');
  await expect.poll(() => requests.at(-1)).toEqual({ page: '0', page_size: '50', sort: 'updated', direction: 'desc' });
  await expect(page.getByRole('textbox', { name: 'Search images…' })).toHaveValue('');
  const before = requests.length;
  await page.goto('/?page=9');
  await expect.poll(() => requests.slice(before).map((query) => query.page)).toEqual(['9', '1']);
  await expect(page).toHaveURL(/page=1$/);
  await expect(page.getByRole('button', { name: 'Next page' })).toBeDisabled();
});

for (const outcome of ['conflict', 'offline']) {
  test(`registry settings recover from a ${outcome} response`, async ({ page }) => {
    let reads = 0;
    const changes = [];
    const disabled = { prevent_tag_overwrite: false, overwrite_exclusions: [], version: 0, updated_at: 0, updated_by: 'system' };
    await page.route('**/api/admin/registry-policy', async (route) => {
      if (route.request().method() === 'PATCH') {
        changes.push(route.request().postDataJSON());
        const status = outcome === 'conflict' ? 409 : 503;
        await route.fulfill({ status, json: { code: outcome === 'conflict' ? 40902 : 50301, message: outcome } });
        return;
      }
      reads += 1;
      if (reads === 1) {
        await route.fulfill({ json: ok(disabled) });
      } else if (outcome === 'conflict') {
        await route.fulfill({ json: ok({ ...disabled, prevent_tag_overwrite: true, version: 1, updated_by: 'other-admin' }) });
      } else {
        await route.abort();
      }
    });
    await signIn(page);
    await page.goto('/admin/settings');
    const toggle = page.getByRole('switch', { name: 'Tag overwrite protection' });
    const exclusions = page.getByLabel('Overwrite exceptions');
    await expect(page.getByText('Using the default value', { exact: false })).toBeVisible();
    await expect(toggle).not.toBeChecked();
    await expect(exclusions).toBeDisabled();
    await expect(exclusions).toHaveValue('');
    await toggle.click();
    await page.getByRole('alertdialog').getByRole('button', { name: 'Enable protection' }).click();
    if (outcome === 'conflict') {
      await expect(page.getByText('Another administrator changed the policy.', { exact: false })).toBeVisible();
      await expect(toggle).toBeChecked();
      await expect(page.getByText(/other-admin.*version 1/)).toBeVisible();
    } else {
      await expect(page.getByText('Could not confirm the update', { exact: false })).toBeVisible();
      await expect(toggle).toHaveCount(0);
      await expect(page.getByRole('button', { name: 'Reload policy' })).toBeEnabled();
      await expect(exclusions).toBeDisabled();
    }
    expect(reads).toBe(2);
    expect(changes).toEqual([{ prevent_tag_overwrite: true, overwrite_exclusions: [], version: 0 }]);
  });
}

test('catalog and tag controls fit a narrow viewport in each language', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await signIn(page);
  const repo = process.env.DOCKERY_TEST_REPOSITORY;
  const checkWidth = async () => {
    await page.evaluate(() => document.fonts.ready);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  };
  for (const language of ['en', 'zh-CN', 'ru']) {
    await page.evaluate(lang => localStorage.setItem('dockery.language', lang), language);
    await page.goto('/');
    await expect(page.locator('html')).toHaveAttribute('lang', language);
    const link = page.getByRole('link', { name: repo, exact: true });
    await expect(link).toBeVisible();
    await checkWidth();
    await link.click();
    const checkbox = page.locator('tbody').getByRole('checkbox').first();
    await expect(checkbox).toBeVisible();
    await checkWidth();
    await checkbox.click();
    await expect(checkbox).toBeChecked();
    await checkWidth();
  }
});
