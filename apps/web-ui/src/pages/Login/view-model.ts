import { ViewModelBase } from 'bizify';
import { currentUserViewModel } from '@/hooks/use-current-user';
import { ApiError } from '@/services/api';

interface State {
  username: string;
  password: string;
  submitting: boolean;
  error: 'required' | 'invalidCredentials' | 'failed' | null;
}

export class LoginViewModel extends ViewModelBase<State> {
  protected $data(): State {
    return { username: '', password: '', submitting: false, error: null };
  }

  setUsername(username: string) {
    Object.assign(this.data, { username, error: null });
  }

  setPassword(password: string) {
    Object.assign(this.data, { password, error: null });
  }

  /** Returns true on success so the page component can navigate. */
  async submit(): Promise<boolean> {
    const { username, password } = this.data;
    if (!username || !password) {
      this.data.error = 'required';
      return false;
    }
    Object.assign(this.data, { submitting: true, error: null });
    try {
      await currentUserViewModel.login(username, password);
      this.data.submitting = false;
      return true;
    } catch (err) {
      const error = err instanceof ApiError && err.code === 40101 ? 'invalidCredentials' : 'failed';
      Object.assign(this.data, { submitting: false, error });
      return false;
    }
  }
}
