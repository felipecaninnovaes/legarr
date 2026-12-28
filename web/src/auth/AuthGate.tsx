import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { ApiError, type AuthStatus, api, onUnauthorized } from "../api";
import { FormError } from "../layout/Field";
import { errorMessage } from "../messages";
import { AuthPage } from "./AuthPage";
import { LoginPage } from "./LoginPage";
import { SetupPage } from "./SetupPage";

type Auth = { username: string; setStatus: (status: AuthStatus) => void };

const AuthContext = createContext<Auth>({ username: "", setStatus: () => {} });

/** Who is logged in, and how to change that. */
export const useAuth = () => useContext(AuthContext);

/**
 * Shows children only to who is logged in. The address stays the same, so a
 * login leads to the page that was asked for. When the session ends, the
 * children go away and their polling stops.
 */
export function AuthGate({ children }: { children: ReactNode }) {
  const [status, setCurrent] = useState<AuthStatus>();
  const [error, setError] = useState<Error>();
  const version = useRef(0);

  const setStatus = useCallback((next: AuthStatus) => {
    version.current++; // an answer still on its way is out of date
    setError(undefined);
    setCurrent(next);
  }, []);

  const load = useCallback(async () => {
    const asked = ++version.current;
    let next: AuthStatus | undefined;
    let failure: Error | undefined;
    try {
      next = await api.authStatus();
    } catch (e) {
      failure = e as Error;
    }
    if (asked !== version.current) return;
    // A 401 here comes from a proxy: the login of legarr would not help.
    if (next || (failure instanceof ApiError && failure.status === 401))
      setCurrent(next);
    setError(failure);
  }, []);

  useEffect(() => {
    void load();
    return onUnauthorized(() => {
      setStatus({ state: "login" });
      void load(); // after reset-auth there is no account to log in to
    });
  }, [load, setStatus]);

  if (!status) {
    if (!error) return null; // the answer takes a moment
    return (
      <AuthPage title="Não foi possível abrir o legarr">
        <FormError>{errorMessage(error)}</FormError>
        <button type="button" onClick={load}>
          Tentar de novo
        </button>
      </AuthPage>
    );
  }
  if (status.state === "setup") return <SetupPage onDone={setStatus} />;
  if (status.state === "login") return <LoginPage onDone={setStatus} />;
  return (
    <AuthContext value={{ username: status.username ?? "", setStatus }}>
      {children}
    </AuthContext>
  );
}
