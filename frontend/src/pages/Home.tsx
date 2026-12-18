import { Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useSession } from "../session";

export function Home() {
  const { t } = useI18n();
  const { account } = useSession();
  return (
    <>
      <div>
        <h1 className="text-3xl font-bold">{t("home.welcome", { login: account?.login ?? "" })}</h1>
        <p className="mt-2 max-w-2xl text-muted">{t("home.intro")}</p>
      </div>
      <Card title={t("nav.rounds")}>
        <p className="text-muted">{t("home.noRounds")}</p>
      </Card>
    </>
  );
}
