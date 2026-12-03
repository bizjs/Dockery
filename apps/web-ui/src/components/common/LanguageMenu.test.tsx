import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { afterEach, expect, it, vi } from 'vitest';
import { changeLanguage } from '@/i18n';
import { MainLayout } from '@/layouts/main';
import LoginPage from '@/pages/Login';
import { ApiError } from '@/services/api';
import { authService } from '@/services/auth.service';

afterEach(() => {
  window.localStorage.clear();
  vi.restoreAllMocks();
});

it('uses the same language options on the login page and in the signed-in header', async () => {
  const user = userEvent.setup();
  vi.spyOn(authService, 'login')
    .mockRejectedValueOnce(new ApiError(401, 40101, 'invalid credentials'))
    .mockResolvedValueOnce({ id: 1, username: 'alex', role: 'admin' });
  await changeLanguage('en');
  render(
    <MemoryRouter initialEntries={['/login']}>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/" element={<MainLayout />} />
      </Routes>
    </MemoryRouter>,
  );

  await user.type(screen.getByLabelText('Username'), 'alex');
  await user.type(screen.getByLabelText('Password'), 'test-password');
  await user.click(screen.getByRole('button', { name: 'Sign in' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Invalid username or password.');

  await user.click(screen.getByRole('button', { name: 'Language' }));
  const loginOptions = screen.getAllByRole('menuitemradio').map((item) => item.textContent);
  expect(screen.getByRole('menuitemradio', { name: 'English' })).toBeChecked();
  await user.click(screen.getByRole('menuitemradio', { name: '简体中文' }));

  expect(screen.getByRole('alert')).toHaveTextContent('用户名或密码不正确。');
  expect(screen.getByLabelText('用户名')).toHaveValue('alex');
  expect(document.documentElement.lang).toBe('zh-CN');
  await waitFor(() => expect(window.localStorage.getItem('dockery.language')).toBe('zh-CN'));
  await user.click(screen.getByRole('button', { name: '登录' }));

  await screen.findByRole('button', { name: /alex.*管理员/ });
  const trigger = within(await screen.findByRole('banner')).getByRole('button', { name: '语言' });
  expect(trigger).toBeVisible();
  expect(screen.queryByRole('menu')).not.toBeInTheDocument();
  await user.click(trigger);
  expect(screen.getAllByRole('menuitemradio').map((item) => item.textContent)).toEqual(loginOptions);
  expect(screen.getByRole('menuitemradio', { name: '简体中文' })).toBeChecked();
  await user.click(screen.getByRole('menuitemradio', { name: 'Русский' }));

  expect(screen.getByRole('button', { name: 'Язык' })).toBeVisible();
  expect(screen.getByRole('button', { name: /alex.*Администратор/ })).toBeInTheDocument();
  expect(document.documentElement.lang).toBe('ru');
  await waitFor(() => expect(window.localStorage.getItem('dockery.language')).toBe('ru'));

  await user.click(screen.getByRole('button', { name: /alex.*Администратор/ }));
  const userMenu = within(screen.getByRole('menu'));
  expect(userMenu.getByRole('menuitem', { name: 'Выйти' })).toBeVisible();
  expect(userMenu.queryByRole('menuitemradio')).not.toBeInTheDocument();
});
