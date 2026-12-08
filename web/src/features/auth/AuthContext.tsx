import { createContext, useCallback, useContext, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { ApiError } from '@/shared/api';
import type { UserProfile } from '@/shared/api';
import { getMe, logout } from './api';

interface AuthContextValue {
  user: UserProfile | null;
  loading: boolean;
  sessionDegraded: boolean;
  setUser: (user: UserProfile | null) => void;
  refreshUser: () => Promise<void>;
  logoutUser: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<UserProfile | null>(null);
  const [loading, setLoading] = useState(true);
  const [sessionDegraded, setSessionDegraded] = useState(false);

  const refreshUser = useCallback(async () => {
    try {
      const profile = await getMe();
      setUser(profile);
      setSessionDegraded(false);
    } catch (err) {
      if (err instanceof ApiError && err.isServiceUnavailable) {
        // Redis 会话故障时降级为访客态浏览，并提示写操作暂不可用。
        setSessionDegraded(true);
        setUser(null);
      } else {
        setSessionDegraded(false);
        setUser(null);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refreshUser();
  }, [refreshUser]);

  const logoutUser = useCallback(async () => {
    await logout();
    setUser(null);
  }, []);

  return (
    <AuthContext.Provider
      value={{ user, loading, sessionDegraded, setUser, refreshUser, logoutUser }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used inside AuthProvider');
  }
  return ctx;
}
