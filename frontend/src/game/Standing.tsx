import { Trophy } from "lucide-react";
import { Badge, Card } from "../components/ui";
import { useI18n } from "../i18n";
import type { RoundView } from "./types";

/** The player's own score so far, by its parts. */
export function Standing({ view }: { view: RoundView }) {
  const { t, credits, number } = useI18n();
  const s = view.standing;
  const parts = [
    { key: "value", points: s.value },
    { key: "market", points: s.market },
    { key: "project", points: s.project },
    { key: "tender", points: s.tender },
    { key: "reputation", points: s.reputation },
  ] as const;
  return (
    <Card
      title={t("standing.title")}
      icon={<Trophy className="size-4" />}
      actions={<Badge tone="hot">{t("standing.rank", { rank: s.rank, of: s.of })}</Badge>}
    >
      <p className="font-mono text-lg font-semibold">
        {t("standing.points", { points: number(s.score) })}
      </p>
      <dl className="mt-2 space-y-1 text-sm">
        {parts.map((p) => (
          <div key={p.key} className="flex justify-between gap-3">
            <dt>{t(`standing.${p.key}`)}</dt>
            <dd className="font-mono">
              {number(p.points)} / {number(s.max[p.key])}
            </dd>
          </div>
        ))}
      </dl>
      <p className="mt-2 text-xs text-muted">
        {t("standing.hint", { value: credits(s.company_value) })}
      </p>
    </Card>
  );
}
