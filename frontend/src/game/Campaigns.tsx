import { Megaphone } from "lucide-react";
import { Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { UnsoldCompute } from "./Buildings";
import { useDescribe } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export function Campaigns({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const d = useDescribe();
  const names = new Map(view.companies.map((c) => [c.id, c.name]));
  return (
    <Card title={t("campaign.title")} icon={<Megaphone className="size-4" />}>
      <p className="text-xs text-muted">
        {t("campaign.hint", {
          percent: number(view.rules.campaign_percent),
          days: number(view.rules.campaign_days),
        })}
      </p>
      <UnsoldCompute view={view} />
      <ul className="mt-2 grid gap-x-6 text-sm sm:grid-cols-2">
        {view.campaigns.map((c) => (
          <li
            key={c.item}
            className="flex flex-wrap items-center justify-between gap-2 border-t border-rule py-2"
          >
            <span>
              {d.item(c.item)}
              <span className="ml-2 text-xs text-muted">
                {t("campaign.units", { units: number(c.units) })}
                {c.rivals.length > 0 &&
                  ` · ${t("campaign.rivals", { names: c.rivals.map((id) => names.get(id) ?? "?").join(", ") })}`}
              </span>
            </span>
            {c.end_tick !== undefined ? (
              <span className="text-xs text-good">
                {t("campaign.running", {
                  day: number(Math.floor(c.end_tick / view.round.ticks_per_day) + 1),
                })}
              </span>
            ) : (
              <Button
                size="sm"
                variant="secondary"
                disabled={view.company.capital < c.cost}
                onClick={() => act("campaign", { item: c.item })}
              >
                {t("campaign.start", { cost: credits(c.cost) })}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}
