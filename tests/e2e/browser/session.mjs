import { expect } from '@playwright/test';

export async function signIn(page, username = 'admin', password = process.env.DOCKERY_TEST_ADMIN_PASSWORD) {
  await page.goto('/');
  await expect(page).toHaveURL(/\/login$/);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Images' })).toBeVisible();
}
