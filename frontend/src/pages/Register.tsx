import { type FormEvent, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { type AccountResponse, api } from "../api";
import { Alert, Button, Card, Field, Input, Loading } from "../components/ui";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";
import { useSession } from "../session";

export function Register() {
  const { token = "" } = useParams();
  const { t, error: describe } = useI18n();
  const { setAccount } = useSession();
  const navigate = useNavigate();
  const status = useApi<{ open: boolean }>(`/api/invites/${encodeURIComponent(token)}`);
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [passwordRepeat, setPasswordRepeat] = useState("");
  const { busy, error, run } = useAction();

  if (status.loading) return <Loading />;
  if (!status.data?.open) {
    return (
      <div className="mx-auto max-w-md pt-8">
        <Card title={t("register.invalidTitle")}>
          <p className="text-muted">{t("register.invalidText")}</p>
          <Link to="/login" className="mt-4 inline-block text-accent hover:underline">
            {t("login.title")}
          </Link>
        </Card>
      </div>
    );
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await run(() =>
      api.post<AccountResponse>(`/api/invites/${encodeURIComponent(token)}`, {
        login: login.trim(),
        password,
        password_repeat: passwordRepeat,
      }),
    );
    if (result?.account) {
      setAccount(result.account);
      navigate("/", { replace: true });
    }
  }

  return (
    <div className="mx-auto max-w-sm pt-8">
      <Card title={t("register.title")}>
        <p className="mb-4 text-sm text-muted">{t("register.intro")}</p>
        <form onSubmit={submit} className="space-y-4">
          {error && <Alert>{describe(error)}</Alert>}
          <Field label={t("login.login")} hint={t("register.loginHint")}>
            <Input
              value={login}
              onChange={(e) => setLogin(e.target.value)}
              autoComplete="username"
              autoCapitalize="none"
              pattern="[A-Za-z0-9_.\-]{3,32}"
              required
              autoFocus
            />
          </Field>
          <Field label={t("login.password")} hint={t("register.passwordHint")}>
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="new-password"
              minLength={10}
              required
            />
          </Field>
          <Field label={t("register.passwordRepeat")}>
            <Input
              type="password"
              value={passwordRepeat}
              onChange={(e) => setPasswordRepeat(e.target.value)}
              autoComplete="new-password"
              minLength={10}
              required
            />
          </Field>
          <Button type="submit" busy={busy} className="w-full">
            {t("register.submit")}
          </Button>
        </form>
      </Card>
    </div>
  );
}
