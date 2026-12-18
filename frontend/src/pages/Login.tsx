import { type FormEvent, useState } from "react";
import { Navigate, useLocation, useNavigate } from "react-router";
import { type AccountResponse, api } from "../api";
import { Alert, Button, Card, Field, Input } from "../components/ui";
import { useAction } from "../hooks";
import { useI18n } from "../i18n";
import { useSession } from "../session";

export function Login() {
  const { t, error: describe } = useI18n();
  const { account, setAccount } = useSession();
  const navigate = useNavigate();
  const location = useLocation();
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const { busy, error, run } = useAction();

  const target = (location.state as { from?: string } | null)?.from ?? "/";
  if (account) return <Navigate to={target} replace />;

  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await run(() =>
      api.post<AccountResponse>("/api/login", { login: login.trim(), password }),
    );
    if (result?.account) {
      setAccount(result.account);
      navigate(target, { replace: true });
    }
  }

  return (
    <div className="mx-auto max-w-sm pt-8">
      <Card title={t("login.title")}>
        <form onSubmit={submit} className="space-y-4">
          {error && <Alert>{describe(error)}</Alert>}
          <Field label={t("login.login")}>
            <Input
              value={login}
              onChange={(e) => setLogin(e.target.value)}
              autoComplete="username"
              autoCapitalize="none"
              required
              autoFocus
            />
          </Field>
          <Field label={t("login.password")}>
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="current-password"
              required
            />
          </Field>
          <Button type="submit" busy={busy} className="w-full">
            {t("login.submit")}
          </Button>
        </form>
      </Card>
      <p className="mt-4 text-center text-sm text-muted">{t("login.inviteOnly")}</p>
    </div>
  );
}
