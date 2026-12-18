import { createContext, type ReactNode, useCallback, useContext, useEffect, useState } from "react";
import { type Account, type AccountResponse, api } from "./api";
import { isLocale, type Locale, useI18n } from "./i18n";

type Session = {
  account: Account | null;
  loading: boolean;
  setAccount: (account: Account | null) => void;
  logout: () => Promise<void>;
  /** Switches the UI language and, when logged in, remembers it on the account. */
  changeLocale: (locale: Locale) => void;
};

const SessionContext = createContext<Session | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const { setLocale } = useI18n();
  const [account, setAccountState] = useState<Account | null>(null);
  const [loading, setLoading] = useState(true);

  const setAccount = useCallback(
    (next: Account | null) => {
      setAccountState(next);
      if (next && isLocale(next.locale)) setLocale(next.locale);
    },
    [setLocale],
  );

  useEffect(() => {
    api
      .get<AccountResponse>("/api/me")
      .then((r) => setAccount(r.account))
      .catch(() => setAccount(null))
      .finally(() => setLoading(false));
  }, [setAccount]);

  const logout = useCallback(async () => {
    await api.post("/api/logout");
    setAccountState(null);
  }, []);

  const changeLocale = useCallback(
    (locale: Locale) => {
      setLocale(locale);
      if (account) {
        api
          .put<AccountResponse>("/api/me/locale", { locale })
          .then((r) => setAccountState(r.account))
          .catch(() => {});
      }
    },
    [account, setLocale],
  );

  return (
    <SessionContext.Provider value={{ account, loading, setAccount, logout, changeLocale }}>
      {children}
    </SessionContext.Provider>
  );
}

export function useSession(): Session {
  const value = useContext(SessionContext);
  if (!value) throw new Error("useSession outside SessionProvider");
  return value;
}
