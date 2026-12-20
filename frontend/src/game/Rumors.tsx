import { Ear } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, Select } from "../components/ui";
import { useI18n } from "../i18n";
import { useDescribe } from "./describe";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export function Rumors({ view, act }: { view: RoundView; act: Act }) {
  const { t, label, credits } = useI18n();
  const d = useDescribe(view.buildings);
  const { rules } = view;
  const rivals = view.companies.filter((c) => c.id !== view.company.id && !c.npc);
  const [kind, setKind] = useState(rules.rumor_kinds[0] ?? "low_cash");
  const [target, setTarget] = useState(rivals[0]?.id ?? 0);
  const [item, setItem] = useState("wafer");
  const claim = (k: string, subject: string, it?: string) =>
    label(`rumors.claims.${k}`, k, { subject, item: it ? d.item(it) : "" });
  return (
    <Card title={t("rumors.title")} icon={<Ear className="size-4" />} collapsible>
      {view.rumors.length === 0 ? (
        <p className="text-sm text-muted">{t("rumors.none")}</p>
      ) : (
        <ul className="divide-y divide-rule text-sm">
          {[...view.rumors].reverse().map((r) => (
            <li key={r.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
              <span className="italic">{claim(r.kind, r.subject, r.item)}</span>
              <span className="flex flex-wrap items-center gap-2">
                {r.mine && <Badge>{t("rumors.mine")}</Badge>}
                {r.checked && r.true !== undefined && (
                  <Badge tone={r.true ? "good" : "bad"}>
                    {r.true ? t("rumors.true") : t("rumors.false")}
                  </Badge>
                )}
                {r.planter && <Badge tone="warn">{t("rumors.planter", { name: r.planter })}</Badge>}
                {!r.checked && !r.mine && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={view.company.capital < rules.rumor_check_cost}
                    onClick={() => act("check_rumor", { rumor_id: r.id })}
                  >
                    {t("rumors.check", { cost: credits(rules.rumor_check_cost) })}
                  </Button>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-xs text-muted">
        {t("rumors.hint", {
          check: credits(rules.rumor_check_cost),
          plant: credits(rules.rumor_plant_cost),
        })}
      </p>
      {rivals.length > 0 && (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Select
            value={target}
            onChange={(e) => setTarget(Number(e.target.value))}
            aria-label={t("rumors.target")}
            className="w-auto py-1 text-sm"
          >
            {rivals.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </Select>
          <Select
            value={kind}
            onChange={(e) => setKind(e.target.value)}
            aria-label={t("rumors.kind")}
            className="w-auto py-1 text-sm"
          >
            {rules.rumor_kinds.map((k) => (
              <option key={k} value={k}>
                {label(`rumors.kinds.${k}`, k)}
              </option>
            ))}
          </Select>
          {kind === "hoarding" && (
            <Select
              value={item}
              onChange={(e) => setItem(e.target.value)}
              aria-label={t("rumors.item")}
              className="w-auto py-1 text-sm"
            >
              {view.market.map((m) => (
                <option key={m.item} value={m.item}>
                  {d.item(m.item)}
                </option>
              ))}
            </Select>
          )}
          <Button
            size="sm"
            variant="secondary"
            disabled={view.company.capital < rules.rumor_plant_cost || !target}
            onClick={() =>
              act("plant_rumor", {
                kind,
                target_id: target,
                ...(kind === "hoarding" ? { item } : {}),
              })
            }
          >
            {t("rumors.plant", { cost: credits(rules.rumor_plant_cost) })}
          </Button>
        </div>
      )}
    </Card>
  );
}
