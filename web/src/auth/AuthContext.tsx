import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";

import { api, setAuthToken, setUnauthorizedHandler } from "../api/client";
import type { Identity, Session } from "../api/types";

const TOKEN_KEY = "inventory.token";
const USER_KEY = "inventory.user";

interface AuthState {
  user: Identity | null;
  /** True until the stored token has been checked against the server. */
  loading: boolean;
  login: (email: string, password: string) => Promise<void>;
  register: (email: string, name: string, password: string) => Promise<void>;
  logout: () => void;
}

const AuthContext = createContext<AuthState | null>(null);

function readStoredUser(): Identity | null {
  const raw = localStorage.getItem(USER_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as Identity;
  } catch {
    return null;
  }
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<Identity | null>(readStoredUser);
  const [loading, setLoading] = useState(
    () => localStorage.getItem(TOKEN_KEY) !== null,
  );

  const logout = useCallback(() => {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(USER_KEY);
    setAuthToken(null);
    setUser(null);
  }, []);

  const persist = useCallback((session: Session) => {
    localStorage.setItem(TOKEN_KEY, session.access_token);
    localStorage.setItem(USER_KEY, JSON.stringify(session.user));
    setAuthToken(session.access_token);
    setUser(session.user);
  }, []);

  // A 401 from any request means the token expired or was revoked; sign out
  // rather than leaving a UI where every button fails.
  useEffect(() => {
    setUnauthorizedHandler(logout);
    return () => setUnauthorizedHandler(null);
  }, [logout]);

  // On a reload the token is in localStorage but the client module is fresh.
  // Restore it, then ask the server whether it is still valid: trusting the
  // stored copy would show a logged-in shell that cannot load any data.
  useEffect(() => {
    const stored = localStorage.getItem(TOKEN_KEY);
    if (!stored) {
      setLoading(false);
      return;
    }

    setAuthToken(stored);

    let cancelled = false;
    api
      .me()
      .then((identity) => {
        if (cancelled) return;
        localStorage.setItem(USER_KEY, JSON.stringify(identity));
        setUser(identity);
      })
      .catch(() => {
        // setUnauthorizedHandler already cleared the session on a 401. Anything
        // else (the server being down) leaves the stored token alone so a reload
        // works once it is back.
        if (!cancelled) setUser(readStoredUser());
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, []);

  const login = useCallback(
    async (email: string, password: string) => {
      persist(await api.login(email, password));
    },
    [persist],
  );

  const register = useCallback(
    async (email: string, name: string, password: string) => {
      persist(await api.register(email, name, password));
    },
    [persist],
  );

  const value = useMemo<AuthState>(
    () => ({ user, loading, login, register, logout }),
    [user, loading, login, register, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error("useAuth must be used inside an AuthProvider");
  }
  return context;
}
