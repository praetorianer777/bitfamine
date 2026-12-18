import { Link, NavLink, Outlet, useNavigate } from "react-router";
import { isLocale, locales, useI18n } from "../i18n";
import { useSession } from "../session";
import { cx } from "./ui";

function LanguageSwitch() {
  const { locale, t } = useI18n();
  const { changeLocale } = useSession();
  return (
    <fieldset className="flex rounded-lg border border-rule p-0.5 text-xs font-semibold">
      <legend className="sr-only">{t("nav.language")}</legend>
      {locales.map((option) => (
        <button
          key={option}
          type="button"
          aria-pressed={option === locale}
          onClick={() => isLocale(option) && changeLocale(option)}
          className={cx(
            "rounded-md px-2 py-1 uppercase",
            option === locale ? "bg-ink text-paper" : "text-muted hover:text-ink",
          )}
        >
          {option}
        </button>
      ))}
    </fieldset>
  );
}

function navClass({ isActive }: { isActive: boolean }) {
  return cx(
    "rounded-md px-2 py-1 text-sm font-medium",
    isActive ? "text-accent" : "text-muted hover:text-ink",
  );
}

export function Layout() {
  const { t } = useI18n();
  const { account, logout } = useSession();
  const navigate = useNavigate();

  return (
    <div className="min-h-dvh">
      <header className="border-b-4 border-double border-rule bg-card/60 backdrop-blur">
        <div className="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
          <Link to="/" className="group flex items-baseline gap-3">
            <span className="font-serif text-2xl font-bold tracking-tight">{t("app.name")}</span>
            <span className="hidden text-xs uppercase tracking-[0.2em] text-muted sm:inline">
              {t("app.tagline")}
            </span>
          </Link>
          <nav className="flex flex-wrap items-center gap-1">
            {account && (
              <>
                <NavLink to="/" end className={navClass}>
                  {t("nav.rounds")}
                </NavLink>
                {account.is_admin && (
                  <>
                    <NavLink to="/admin/rounds" className={navClass}>
                      {t("nav.adminRounds")}
                    </NavLink>
                    <NavLink to="/admin/invites" className={navClass}>
                      {t("nav.invites")}
                    </NavLink>
                  </>
                )}
                <span className="px-2 text-sm text-muted">{account.login}</span>
                <button
                  type="button"
                  className="rounded-md px-2 py-1 text-sm text-muted hover:text-accent"
                  onClick={() => logout().then(() => navigate("/login"))}
                >
                  {t("nav.logout")}
                </button>
              </>
            )}
            <LanguageSwitch />
          </nav>
        </div>
      </header>
      <main className="mx-auto max-w-5xl space-y-6 px-4 py-6">
        <Outlet />
      </main>
    </div>
  );
}
