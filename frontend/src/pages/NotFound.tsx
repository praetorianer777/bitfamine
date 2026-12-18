import { Link } from "react-router";
import { Card } from "../components/ui";
import { useI18n } from "../i18n";

export function NotFound() {
  const { t } = useI18n();
  return (
    <div className="mx-auto max-w-md pt-8">
      <Card title={t("notFound.title")}>
        <Link to="/" className="text-accent hover:underline">
          {t("notFound.back")}
        </Link>
      </Card>
    </div>
  );
}
