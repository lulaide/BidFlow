import { apiGet, apiPost } from '@/shared/api';
import type { UserProfile } from '@/shared/api';

export interface RegisterInput {
  username: string;
  nickname: string;
  password: string;
}

export interface LoginInput {
  username: string;
  password: string;
}

interface UserEnvelope {
  user: UserProfile;
}

export async function register(input: RegisterInput): Promise<UserProfile> {
  const data = await apiPost<UserEnvelope>('/api/auth/register', input);
  return data.user;
}

export async function login(input: LoginInput): Promise<UserProfile> {
  const data = await apiPost<UserEnvelope>('/api/auth/login', input);
  return data.user;
}

export async function logout(): Promise<void> {
  await apiPost<{ ok: boolean }>('/api/auth/logout');
}

export async function getMe(signal?: AbortSignal): Promise<UserProfile> {
  const data = await apiGet<UserEnvelope>('/api/auth/me', signal);
  return data.user;
}
