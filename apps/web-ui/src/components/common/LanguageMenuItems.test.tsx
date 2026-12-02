import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { changeLanguage } from '@/i18n';
import { UserMenu } from '@/layouts/main/UserMenu';
import LoginPage from '@/pages/Login';
import { ApiError } from '@/services/api';
import { authService } from '@/services/auth.service';

afterEach(() => {
  window.localStorage.clear();
  vi.restoreAllMocks();
});

it('switches language on the login page and in the signed-in user menu', async () => {
  const user = userEvent.setup();
  vi.spyOn(authService, 'login')
    .mockRejectedValueOnce(new ApiError(401, 40101, 'invalid credentials'))
    .mockResolvedValueOnce({ id: 1, username: 'alex', role: 'admin' });
  await changeLanguage('en');
  render(
    <MemoryRouter initialEntries={['/login']}>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/" element={<UserMenu />} />
      </Routes>
    </MemoryRouter>,
  );

  await user.type(screen.getByLabelText('Username'), 'alex');
  await user.type(screen.getByLabelText('Password'), 'test-password');
  await user.click(screen.getByRole('button', { name: 'Sign in' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Invalid username or password.');

  await user.click(screen.getByRole('button', { name: 'Language' }));
  expect(screen.getByRole('menuitemradio', { name: 'English' })).toBeChecked();
  await user.click(screen.getByRole('menuitemradio', { name: '简体中文' }));

  expect(screen.getByRole('alert')).toHaveTextContent('用户名或密码不正确。');
  expect(screen.getByLabelText('用户名')).toHaveValue('alex');
  expect(document.documentElement.lang).toBe('zh-CN');
  await waitFor(() => expect(window.localStorage.getItem('dockery.language')).toBe('zh-CN'));
  await user.click(screen.getByRole('button', { name: '登录' }));

  await user.click(await screen.findByRole('button', { name: /alex.*管理员/ }));
  expect(screen.getByRole('menuitem', { name: '退出登录' })).toBeInTheDocument();
  expect(screen.getByRole('menuitemradio', { name: '简体中文' })).toBeChecked();
  await user.click(screen.getByRole('menuitemradio', { name: 'English' }));

  expect(screen.getByRole('button', { name: /alex.*Admin/ })).toBeInTheDocument();
  expect(document.documentElement.lang).toBe('en');
  await waitFor(() => expect(window.localStorage.getItem('dockery.language')).toBe('en'));
});
