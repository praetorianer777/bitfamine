import { Cpu, LogOut, Menu, Monitor, Moon, Sun, X } from "lucide-react";
import { useState } from "react";
import { Link, NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { isLocale, locales, useI18n } from "../i18n";
import { useSession } from "../session";
import { applyTheme, storedTheme, type Theme, themes } from "../theme";
import { cx } from "./ui";

function LanguageSwitch() {
  const { locale, t } = useI18n();
  const { changeLocale } = useSession();
  return (
    <fieldset className="flex rounded-md border border-rule p-0.5 font-mono text-xs font-semibold">
      <legend className="sr-only">{t("nav.language")}</legend>
      {locales.map((option) => (
        <button
          key={option}
          type="button"
          aria-pressed={option === locale}
          onClick={() => isLocale(option) && changeLocale(option)}
          className={cx(
            "rounded px-2 py-1 uppercase",
            option === locale ? "bg-accent text-paper" : "text-muted hover:text-accent",
          )}
        >
          {option}
        </button>
      ))}
    </fieldset>
  );
}

const themeIcons = { system: Monitor, dark: Moon, light: Sun };

function ThemeSwitch() {
  const { t, label } = useI18n();
  const [theme, setTheme] = useState<Theme>(storedTheme);
  const next = themes[(themes.indexOf(theme) + 1) % themes.length] ?? "system";
  const Icon = themeIcons[theme];
  const name = label(`nav.themes.${theme}`);
  return (
    <button
      type="button"
      className="rounded p-1.5 text-muted hover:text-accent"
      onClick={() => {
        applyTheme(next);
        setTheme(next);
      }}
      title={`${t("nav.theme")}: ${name}`}
      aria-label={`${t("nav.theme")}: ${name}`}
    >
      <Icon className="size-4" />
    </button>
  );
}

function navClass({ isActive }: { isActive: boolean }) {
  return cx(
    "rounded px-2 py-1.5 text-sm font-medium uppercase tracking-wider",
    isActive ? "text-accent text-glow" : "text-muted hover:text-ink",
  );
}

export function Layout() {
  const { t } = useI18n();
  const { account, logout } = useSession();
  const navigate = useNavigate();
  const location = useLocation();
  const [open, setOpen] = useState(false);
  const [path, setPath] = useState(location.pathname);
  if (path !== location.pathname) {
    setPath(location.pathname);
    setOpen(false);
  }

  return (
    <div className="min-h-dvh">
      <header className="sticky top-0 z-30 border-b border-rule bg-paper/80 backdrop-blur-md">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-4 py-3">
          <Link to="/" className="flex items-center gap-2.5">
            <Cpu className="size-6 text-accent drop-shadow-[0_0_6px_var(--color-accent)]" />
            <span className="font-display text-lg font-extrabold uppercase tracking-[0.2em] text-glow">
              {t("app.name")}
            </span>
            <span className="hidden font-mono text-[0.68rem] uppercase tracking-widest text-hot lg:inline">
              {"// "}
              {t("app.tagline")}
            </span>
          </Link>
          {account && (
            <button
              type="button"
              className="rounded p-1.5 text-muted hover:text-accent md:hidden"
              onClick={() => setOpen(!open)}
              aria-expanded={open}
              aria-label={t("nav.menu")}
            >
              {open ? <X className="size-5" /> : <Menu className="size-5" />}
            </button>
          )}
          <nav
            className={cx(
              "items-center gap-1 md:flex",
              account ? "hidden" : "flex",
              open &&
                "absolute inset-x-0 top-full flex! flex-col items-stretch border-b border-rule bg-paper/95 px-4 py-3 backdrop-blur-md",
            )}
          >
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
                    <NavLink to="/admin/llm" className={navClass}>
                      {t("nav.llmLog")}
                    </NavLink>
                  </>
                )}
                <span className="px-2 font-mono text-xs text-muted md:border-l md:border-rule md:pl-3">
                  {account.login}
                </span>
                <button
                  type="button"
                  className="flex items-center gap-1.5 rounded px-2 py-1.5 text-sm text-muted hover:text-hot"
                  onClick={() => logout().then(() => navigate("/login"))}
                >
                  <LogOut className="size-4" />
                  <span className="md:sr-only">{t("nav.logout")}</span>
                </button>
              </>
            )}
            <div className={cx("flex items-center gap-1", open && "pt-2")}>
              <ThemeSwitch />
              <LanguageSwitch />
            </div>
          </nav>
        </div>
      </header>
      <main className="mx-auto max-w-6xl space-y-6 px-4 py-6 pb-24 md:pb-6">
        <Outlet />
      </main>
    </div>
  );
}
