import { PackageSearch } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useDescribe } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

function Listing({ view, act, l }: { view: RoundView; act: Act; l: RoundView["gray"][number] }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const [units, setUnits] = useState(Math.min(l.available, 50));
  return (
    <li className="space-y-2 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span>
          {t("gray.listing", {
            units: number(l.units),
            item: d.item(l.item),
            price: credits(l.price),
          })}
        </span>
        {l.quality ? (
          <Badge tone={l.quality === "genuine" ? "good" : "bad"}>
            {label(`gray.quality.${l.quality}`, l.quality, {
              bad: number(Math.round((l.bad_bps ?? 0) / 100)),
            })}
          </Badge>
        ) : (
          <Badge>{t("gray.unknown")}</Badge>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {!l.quality && l.available > 0 && (
          <Button size="sm" variant="ghost" onClick={() => act("test_gray", { listing_id: l.id })}>
            {t("gray.test", { cost: credits(l.test_cost) })}
          </Button>
        )}
        <input
          type="number"
          min={1}
          max={l.available}
          value={units}
          onChange={(e) => setUnits(Math.max(1, Math.min(l.available, Number(e.target.value))))}
          aria-label={t("gray.units")}
          className="w-24 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
        />
        {l.available === 0 && <span className="text-xs text-warn">{t("gray.taken")}</span>}
        <Button
          size="sm"
          variant="secondary"
          disabled={l.available === 0 || view.company.capital < units * l.price}
          onClick={() => act("buy_gray", { listing_id: l.id, units })}
        >
          {t("gray.buy", { cost: credits(units * l.price) })}
        </Button>
      </div>
    </li>
  );
}

export function Gray({ view, act }: { view: RoundView; act: Act }) {
  const { t } = useI18n();
  return (
    <Card title={t("gray.title")} icon={<PackageSearch className="size-4" />} collapsible>
      <p className="text-xs text-muted">{t("gray.hint")}</p>
      {view.gray.length === 0 ? (
        <p className="mt-2 text-sm text-muted">{t("gray.none")}</p>
      ) : (
        <ul className="divide-y divide-rule text-sm">
          {view.gray.map((l) => (
            <Listing key={l.id} view={view} act={act} l={l} />
          ))}
        </ul>
      )}
    </Card>
  );
}
